package postgres

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConcurrentDeliveries(t *testing.T) {
	t.Parallel()

	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Concurrent deliveries")), 15*time.Second)
	defer cancel()

	slowStarted := make(chan string, 2)
	fastReceived := make(chan string, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			slowStarted <- r.Header.Get("Idempotency-Key")
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		case "/fast":
			fastReceived <- r.Header.Get("Idempotency-Key")
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	defer unblock()

	slow := createReceiver(t, s, ctx, signal.Receiver{
		Name:     "Slow",
		Kind:     signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{URL: server.URL + "/slow"},
	})
	fast := createReceiver(t, s, ctx, signal.Receiver{
		Name:     "Fast",
		Kind:     signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{URL: server.URL + "/fast"},
	})
	first := createSignal(t, s, ctx, signal.Record{
		Title:         "First",
		ExpectedEvery: time.Hour,
		Receivers:     []string{slow.ID},
	})
	second := createSignal(t, s, ctx, signal.Record{
		Title:         "Second",
		ExpectedEvery: time.Hour,
		Receivers:     []string{fast.ID},
	})
	require.NoError(t, s.Fail(ctx, first.ID, ""))
	require.NoError(t, s.Ping(ctx, first.ID, ""))
	require.NoError(t, s.Fail(ctx, second.ID, ""))

	sender := notification.NewSender("test")
	// attempt returns the result of the background delivery transaction.
	type attempt struct {
		// result carries the completed delivery attempt.
		result signal.DeliveryResult
		// err carries the operation's error for assertions.
		err error
	}
	start := func() <-chan attempt {
		done := make(chan attempt, 1)
		go func() { result, err := s.DeliverNext(ctx, sender.Send); done <- attempt{result, err} }()
		return done
	}
	firstDone := start()
	var firstKey string
	select {
	case firstKey = <-slowStarted:
	case <-ctx.Done():
		t.Fatal("slow receiver did not start")
	}
	require.NotEmpty(t, firstKey)

	// An unrelated destination must complete while the first receiver remains locked.
	fastDone := start()
	select {
	case key := <-fastReceived:
		require.NotEmpty(t, key)
	case <-ctx.Done():
		t.Fatal("unrelated receiver blocked behind slow delivery")
	}
	select {
	case completed := <-fastDone:
		require.NoError(t, completed.err)
		require.NoError(t, completed.result.Failure)
		require.Equal(t, fast.ID, completed.result.ReceiverID)
	case <-ctx.Done():
		t.Fatal("unrelated delivery did not commit")
	}

	// The recovery for the same receiver is not eligible until its missing event commits.
	result, err := s.DeliverNext(ctx, sender.Send)
	require.NoError(t, err)
	require.False(t, result.Attempted)
	unblock()
	select {
	case completed := <-firstDone:
		require.NoError(t, completed.err)
		require.NoError(t, completed.result.Failure)
		require.Equal(t, firstKey, completed.result.DeliveryID)
	case <-ctx.Done():
		t.Fatal("slow delivery did not commit")
	}
	result, err = s.DeliverNext(ctx, sender.Send)
	require.NoError(t, err)
	require.NoError(t, result.Failure)
	require.True(t, result.Attempted)
	require.Equal(t, slow.ID, result.ReceiverID)
	assert.NotEqual(t, firstKey, result.DeliveryID)
}

func TestDeliveryReplayAfterCancellation(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Interrupted delivery"))
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Receiver", Kind: signal.ReceiverWebhook})
	record := createSignal(t, s, ctx, signal.Record{
		Title:         "Backup",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))

	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()
	var firstKey string
	_, err := s.DeliverNext(interrupted, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
		firstKey = event.DeliveryID
		// Simulate loss of the worker after remote acceptance but before the database commit.
		cancel()
		return nil
	})
	require.Error(t, err)
	require.NotEmpty(t, firstKey)

	var result signal.DeliveryResult
	require.Eventually(t, func() bool {
		var retryErr error
		result, retryErr = s.DeliverNext(ctx, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
			assert.Equal(t, firstKey, event.DeliveryID)
			return nil
		})
		return retryErr == nil && result.Attempted
	}, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, result.Failure)
	assert.Equal(t, 1, result.Attempt)
}

func TestHookglassDelivery(t *testing.T) {
	t.Parallel()

	address := strings.TrimSpace(os.Getenv("ECHO_TEST_HOOKGLASS_URL"))
	if address == "" {
		t.Skip("set ECHO_TEST_HOOKGLASS_URL to a local Hookglass /hmac endpoint")
	}
	key := os.Getenv("ECHO_TEST_HOOKGLASS_SIGNING_KEY")
	require.True(t, security.ValidSecret(key), "set ECHO_TEST_HOOKGLASS_SIGNING_KEY to a valid test signing key")

	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Hookglass")), 15*time.Second)
	defer cancel()

	// Verify that the destination rejects unsigned requests before testing signed delivery.
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(`{"source":"echo-unsigned-test"}`))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	require.NoError(t, err)
	_ = response.Body.Close()
	require.Equal(t, http.StatusUnauthorized, response.StatusCode, "Hookglass must require a valid signature")

	receiver := createReceiver(t, s, ctx, signal.Receiver{
		Name: "Hookglass",
		Kind: signal.ReceiverWebhook,
		Settings: signal.ReceiverSettings{
			URL:        address,
			Method:     http.MethodPost,
			Body:       `{"source":"echo-integration","event":{{ .Status | json }}}`,
			Headers:    map[string]string{"Content-Type": "application/json"},
			SigningKey: key,
		},
	})
	record := createSignal(t, s, ctx, signal.Record{
		Title:         "Hookglass test",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))
	require.NoError(t, s.Ping(ctx, record.ID, ""))

	sender := notification.NewSender("integration")
	for range 2 {
		result, err := s.DeliverNext(ctx, sender.Send)
		require.NoError(t, err)
		require.True(t, result.Attempted)
		require.Equal(t, receiver.ID, result.ReceiverID)
		require.NoError(t, result.Failure)
	}
	result, err := s.DeliverNext(ctx, sender.Send)
	require.NoError(t, err)
	assert.False(t, result.Attempted)
}

func TestConcurrentReports(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Concurrent reports")), 20*time.Second)
	defer cancel()
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Receiver", Kind: signal.ReceiverWebhook})
	record := createSignal(t, s, ctx, signal.Record{
		Title:         "Backup",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})

	report := func(fn func(context.Context, string, string) error) {
		t.Helper()
		const reports = 12
		var workers sync.WaitGroup
		start := make(chan struct{})
		results := make(chan error, reports)
		for range reports {
			workers.Go(func() {
				<-start
				results <- fn(ctx, record.ID, "")
			})
		}
		close(start)
		workers.Wait()
		close(results)
		for err := range results {
			require.NoError(t, err)
		}
	}
	report(s.Fail)
	report(s.Ping)

	saved, err := s.Signal(ctx, record.ID)
	require.NoError(t, err)
	require.Equal(t, signal.Active, saved.Status)
	var missing, restored int
	err = s.db.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE kind = 'missing'), count(*) FILTER (WHERE kind = 'restored')
FROM signal_events WHERE signal_id = $1
`, record.ID).Scan(&missing, &restored)
	require.NoError(t, err)
	assert.Equal(t, 1, missing)
	assert.Equal(t, 1, restored)
	var queued int
	require.NoError(t, s.db.QueryRow(ctx, `SELECT count(*) FROM deliveries WHERE receiver_id = $1`, receiver.ID).Scan(&queued))
	assert.Equal(t, 2, queued)
}

func TestReceiverMutationDuringDelivery(t *testing.T) {
	t.Parallel()
	t.Run("mute", func(t *testing.T) {
		t.Parallel()
		testReceiverMutationDuringDelivery(t, false)
	})
	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		testReceiverMutationDuringDelivery(t, true)
	})
}

// testReceiverMutationDuringDelivery exercises receiver changes during an active delivery.
func testReceiverMutationDuringDelivery(t *testing.T, deleting bool) {
	t.Helper()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Receiver mutation during delivery")), 15*time.Second)
	defer cancel()
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Receiver", Kind: signal.ReceiverWebhook})
	record := createSignal(t, s, ctx, signal.Record{
		Title:         "Backup",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))
	require.NoError(t, s.Ping(ctx, record.ID, ""))

	started := make(chan struct{})
	release := make(chan struct{})
	delivered := make(chan error, 1)
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	go func() {
		_, err := s.DeliverNext(ctx, func(ctx context.Context, _ signal.Receiver, _ signal.Event) error {
			close(started)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		delivered <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("delivery did not start")
	}

	mutated := make(chan error, 1)
	go func() {
		if deleting {
			mutated <- s.DeleteReceiver(ctx, receiver.ID)
			return
		}
		mutated <- s.SetSignalReceiverEnabled(ctx, record.ID, receiver.ID, false)
	}()
	// Muting or deleting must wait for the in-flight queue or receiver lock.
	// Observe the database lock rather than assuming a goroutine has reached its query.
	require.Eventually(t, func() bool {
		var blocked bool
		err := s.db.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM pg_stat_activity a
    JOIN pg_locks l ON l.pid = a.pid
    WHERE a.wait_event_type = 'Lock'
      AND l.relation IN ('deliveries'::regclass, 'receivers'::regclass)
      AND cardinality(pg_blocking_pids(a.pid)) > 0
)
`).Scan(&blocked)
		return err == nil && blocked
	}, 5*time.Second, 20*time.Millisecond)
	unblock()
	select {
	case err := <-delivered:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("delivery did not finish")
	}
	select {
	case err := <-mutated:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("receiver mutation did not finish")
	}
	result, err := s.DeliverNext(ctx, func(context.Context, signal.Receiver, signal.Event) error { return nil })
	require.NoError(t, err)
	require.False(t, result.Attempted)
	saved, err := s.Signal(ctx, record.ID)
	require.NoError(t, err)
	if deleting {
		assert.Empty(t, saved.Receivers)
		return
	}
	assert.Equal(t, []string{receiver.ID}, saved.DisabledReceivers)
}
