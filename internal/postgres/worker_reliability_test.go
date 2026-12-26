package postgres

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// deliveryWorkerSchemaEnv selects the existing isolated schema for the subprocess fixture.
const deliveryWorkerSchemaEnv = "ECHO_TEST_DELIVERY_WORKER_SCHEMA"

// TestDeliveryWorkerProcess is launched only by the process-failure test, using its isolated schema.
func TestDeliveryWorkerProcess(t *testing.T) {
	schema := os.Getenv(deliveryWorkerSchemaEnv)
	if schema == "" {
		t.Skip("delivery worker subprocess fixture")
	}

	cfg, err := pgxpool.ParseConfig(os.Getenv("ECHO_TEST_DATABASE_URL"))
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	defer db.Close()

	s, err := New(db, "0123456789abcdef0123456789abcdef", testIconCatalog(t), maintenance.DefaultPolicy(), signal.DefaultRetryPolicy())
	require.NoError(t, err)
	signal.RunDispatcher(t.Context(), s, s, notification.NewSender("test").Send, slog.Default(), 1, nil)
}

// receivedDelivery captures the identity and rendered body observed by the HTTP destination.
type receivedDelivery struct {
	// key is the stable idempotency key transmitted by Echo.
	key  string
	body string
}

func TestDeliveryWorkerRecoversAfterProcessDeath(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	// Keep the retry short, but let the actual worker timer handle it.
	s.retryPolicy.InitialDelay = time.Second
	s.retryPolicy.MaxDelay = time.Second
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Worker recovery")), 40*time.Second)
	defer cancel()

	received := make(chan receivedDelivery, 8)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		number := requests.Add(1)
		select {
		case received <- receivedDelivery{key: r.Header.Get("Idempotency-Key"), body: string(body)}:
		case <-ctx.Done():
			return
		}
		if number == 1 {
			// The destination has received the payload, but the sender has not received a response.
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		if number == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() { cancel(); server.Close() }()

	receiver := createReceiver(t, s, ctx, signal.Receiver{
		Name: "Receiver",
		Kind: signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{
			URL:    server.URL,
			Method: http.MethodPost,
			Body:   `{{ .Status }}`,
		},
	})
	record := createSignal(t, s, ctx, signal.SaveRequest{
		Title: "Backup", ExpectedEvery: time.Hour, Receivers: []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))
	require.NoError(t, s.Ping(ctx, record.ID, ""))

	stop := startDeliveryWorkerProcess(t, ctx, s)
	first := awaitReceivedDelivery(t, ctx, received)
	require.NotEmpty(t, first.key)
	require.Equal(t, "missing", first.body)
	stop()
	assertInterruptedDelivery(t, ctx, s)
	blocked, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.Nil(t, blocked, "process death must not release an unexpired persistent lease")

	// Shorten only the abandoned lease, leaving the successor to discover and process its deadline.
	_, err = s.db.Exec(ctx, `UPDATE deliveries SET lease_expires_at = clock_timestamp() + interval '3 seconds' WHERE lease_token IS NOT NULL`)
	require.NoError(t, err)
	stopWorker := startReliabilityDispatcher(ctx, s)
	defer stopWorker()

	replay := awaitReceivedDelivery(t, ctx, received)
	assert.Equal(t, first, replay, "an interrupted delivery must retain its identity and event")
	retry := awaitReceivedDelivery(t, ctx, received)
	assert.Equal(t, first, retry, "a failed replay must wake automatically for its retry")
	restored := awaitReceivedDelivery(t, ctx, received)
	assert.Equal(t, "restored", restored.body)
	assert.NotEmpty(t, restored.key)
	assert.NotEqual(t, first.key, restored.key)

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assertCompletedRecovery(c, ctx, s)
	}, 5*time.Second, 20*time.Millisecond)
	stopWorker()
	assert.Equal(t, int32(4), requests.Load())
}

// startDeliveryWorkerProcess starts an independent worker and returns a synchronous, idempotent kill function.
func startDeliveryWorkerProcess(t *testing.T, ctx context.Context, s *Store) func() {
	t.Helper()
	executable, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestDeliveryWorkerProcess$", "-test.timeout=45s")
	cmd.Env = append(cmd.Environ(), deliveryWorkerSchemaEnv+"="+s.db.Config().ConnConfig.RuntimeParams["search_path"])
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	require.NoError(t, cmd.Start())

	stopped := false
	// Reap the subprocess before the isolated database schema is removed, even on failure.
	t.Cleanup(func() {
		if !stopped {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		if t.Failed() {
			t.Logf("worker subprocess output:\n%s", output.String())
		}
	})
	return func() {
		if stopped {
			return
		}
		require.NoError(t, cmd.Process.Kill())
		err := cmd.Wait()
		stopped = true
		require.Error(t, err, "a killed process must not exit successfully")
	}
}

// startReliabilityDispatcher runs the production dispatcher until the returned stop function is called.
func startReliabilityDispatcher(ctx context.Context, s *Store) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		signal.RunDispatcher(ctx, s, s, notification.NewSender("test").Send, logger, 2, nil)
	}()
	return func() {
		cancel()
		<-done
	}
}

// startReliabilityScheduler runs the elected production scheduler until the returned stop function is called.
func startReliabilityScheduler(ctx context.Context, s *Store) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		signal.RunSchedulerWorker(ctx, s, logger, nil, nil)
	}()
	return func() {
		cancel()
		<-done
	}
}

func awaitReceivedDelivery(t *testing.T, ctx context.Context, received <-chan receivedDelivery) receivedDelivery {
	t.Helper()
	select {
	case request := <-received:
		return request
	case <-ctx.Done():
		t.Fatal("notification did not reach the destination before the test deadline")
		return receivedDelivery{}
	}
}

// assertInterruptedDelivery verifies that a killed process leaves durable work without acknowledging it.
func assertInterruptedDelivery(t *testing.T, ctx context.Context, s *Store) {
	t.Helper()
	var queued, leased, attempts int
	err := s.db.QueryRow(ctx, `
SELECT count(*), count(*) FILTER (WHERE lease_token IS NOT NULL)
FROM deliveries
`).Scan(&queued, &leased)
	require.NoError(t, err)
	assert.Equal(t, 2, queued)
	assert.Equal(t, 1, leased)
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM delivery_attempts`).Scan(&attempts))
	assert.Zero(t, attempts)
}

// assertCompletedRecovery checks the committed queue, ledger and retry history after process recovery.
func assertCompletedRecovery(t assert.TestingT, ctx context.Context, s *Store) {
	var queued, delivered, attempts, retries int
	err := s.db.QueryRow(ctx, `
SELECT (SELECT count(*) FROM deliveries),
       (SELECT count(*) FROM notification_deliveries WHERE status = 'delivered'),
       count(*), count(*) FILTER (WHERE outcome = 'retrying')
FROM delivery_attempts
`).Scan(&queued, &delivered, &attempts, &retries)
	if !assert.NoError(t, err) {
		return
	}
	assert.Zero(t, queued)
	assert.Equal(t, 2, delivered)
	assert.Equal(t, 3, attempts, "the interrupted request must not count as a committed attempt")
	assert.Equal(t, 1, retries)
}

func TestWorkerExpiresRunBeforeLateCompletion(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Worker timeouts")), 20*time.Second)
	defer cancel()

	received := make(chan receivedDelivery, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case received <- receivedDelivery{key: r.Header.Get("Idempotency-Key"), body: string(body)}:
		case <-ctx.Done():
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer func() { cancel(); server.Close() }()
	receiver := createReceiver(t, s, ctx, signal.Receiver{
		Name: "Receiver", Kind: signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{URL: server.URL, Method: http.MethodPost, Body: `{{ .Status }}`},
	})
	record := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Backup",
		ExpectedEvery: time.Hour,
		Limits:        signal.ExecutionLimits{MaxRuntime: time.Hour},
		Receivers:     []string{receiver.ID},
	})
	stopDispatcher := startReliabilityDispatcher(ctx, s)
	defer stopDispatcher()
	stopScheduler := startReliabilityScheduler(ctx, s)
	defer stopScheduler()

	reportRun(t, s, ctx, record.ID, "", "start", runA)

	// Exercise the production scheduler's timer without waiting for the configured one-hour limit.
	_, err := s.db.Exec(ctx, `UPDATE signal_runs SET deadline = clock_timestamp() + interval '1 second' WHERE signal_id = $1 AND run_id = $2::uuid`, record.ID, runA)
	require.NoError(t, err)
	missing := awaitReceivedDelivery(t, ctx, received)
	assert.Equal(t, "missing", missing.body)
	assert.NotEmpty(t, missing.key)

	reportRun(t, s, ctx, record.ID, "", "0", runA)
	saved, err := s.Signal(ctx, record.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Missing, saved.Status)
	assert.Equal(t, "Runtime exceeded", saved.FailureReason)
	assert.Equal(t, []string{"missing"}, failureEventKinds(t, s, ctx, record.ID))

	reportRun(t, s, ctx, record.ID, "", "start", runB)
	reportRun(t, s, ctx, record.ID, "", "0", runB)
	restored := awaitReceivedDelivery(t, ctx, received)
	assert.Equal(t, "restored", restored.body)
	assert.NotEqual(t, missing.key, restored.key)
	saved, err = s.Signal(ctx, record.ID)
	require.NoError(t, err)
	assert.Equal(t, signal.Active, saved.Status)

	history, err := s.ExecutionHistory(ctx, record.ID, "24h")
	require.NoError(t, err)
	require.Len(t, history.Runs, 2)
	assert.Equal(t, runA, history.Runs[1].RunID)
	assert.Equal(t, signal.RunTimedOut, history.Runs[1].Outcome)
	assert.Equal(t, runB, history.Runs[0].RunID)
	assert.Equal(t, signal.RunSucceeded, history.Runs[0].Outcome)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var queued, delivered int
		err := s.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM deliveries), count(*) FROM notification_deliveries WHERE status = 'delivered'`).Scan(&queued, &delivered)
		if assert.NoError(c, err) {
			assert.Zero(c, queued)
			assert.Equal(c, 2, delivered)
		}
	}, 5*time.Second, 20*time.Millisecond)
	stopScheduler()
	stopDispatcher()
	assert.Empty(t, received)
}
