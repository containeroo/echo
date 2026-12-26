package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

func TestIndependentDispatchers(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Independent dispatchers")), 10*time.Second)
	defer cancel()
	slow := createReceiver(t, s, ctx, signal.Receiver{Name: "Slow", Kind: signal.ReceiverWebhook})
	fast := createReceiver(t, s, ctx, signal.Receiver{Name: "Fast", Kind: signal.ReceiverWebhook})
	first := createSignal(t, s, ctx, signal.SaveRequest{Title: "First", ExpectedEvery: time.Hour, Receivers: []string{slow.ID}})
	second := createSignal(t, s, ctx, signal.SaveRequest{Title: "Second", ExpectedEvery: time.Hour, Receivers: []string{fast.ID}})
	require.NoError(t, s.Fail(ctx, first.ID, ""))
	slowStarted, fastStarted, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	send := func(ctx context.Context, receiver signal.Receiver, _ signal.Event) error {
		if receiver.ID == slow.ID {
			close(slowStarted)
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		} else {
			close(fastStarted)
		}
		return nil
	}
	done := make(chan struct{}, 2)
	start := func() {
		go func() { signal.RunDispatcher(ctx, s, s, send, slog.Default(), 1, nil); done <- struct{}{} }()
	}
	start()
	select {
	case <-slowStarted:
	case <-ctx.Done():
		t.Fatal("first dispatcher did not start slow delivery")
	}
	require.NoError(t, s.Fail(ctx, second.ID, ""))
	start()
	select {
	case <-fastStarted:
	case <-ctx.Done():
		t.Fatal("second dispatcher did not start independent delivery")
	}
	once.Do(func() { close(release) })
	cancel()
	<-done
	<-done
}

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
	first := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "First",
		ExpectedEvery: time.Hour,
		Receivers:     []string{slow.ID},
	})
	second := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Second",
		ExpectedEvery: time.Hour,
		Receivers:     []string{fast.ID},
	})
	require.NoError(t, s.Fail(ctx, first.ID, ""))
	require.NoError(t, s.Ping(ctx, first.ID, ""))
	require.NoError(t, s.Fail(ctx, second.ID, ""))

	sender := notification.NewSender("test")
	type attempt struct {
		result signal.DeliveryResult
		err    error
	}
	start := func() <-chan attempt {
		done := make(chan attempt, 1)
		go func() { result, err := signal.DeliverNext(ctx, s, sender.Send); done <- attempt{result, err} }()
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
	assert.Zero(t, s.db.Stat().AcquiredConns(), "a network send must not hold a pooled connection")

	// An unrelated destination must complete while the first send is in flight.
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

	// The recovery for the same assignment is not eligible until its missing event commits.
	result, err := signal.DeliverNext(ctx, s, sender.Send)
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
	result, err = signal.DeliverNext(ctx, s, sender.Send)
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
	record := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Backup",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))

	interrupted, cancel := context.WithCancel(ctx)
	defer cancel()
	var firstKey string
	_, err := signal.DeliverNext(interrupted, s, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
		firstKey = event.DeliveryID
		// Simulate loss of the worker after remote acceptance but before the database commit.
		cancel()
		return nil
	})
	require.Error(t, err)
	require.NotEmpty(t, firstKey)

	deadline, err := s.NextDeliveryDeadline(ctx)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(deliveryLeaseDuration), deadline, 2*time.Second)
	result, err := signal.DeliverNext(ctx, s, func(context.Context, signal.Receiver, signal.Event) error {
		t.Error("unexpired lease was reclaimed")
		return nil
	})
	require.NoError(t, err)
	require.False(t, result.Attempted)

	// Advance the persisted lease deadline rather than sleeping through its full duration.
	_, err = s.db.Exec(ctx, `UPDATE deliveries SET lease_expires_at = now() - interval '1 second'`)
	require.NoError(t, err)
	result, err = signal.DeliverNext(ctx, s, func(_ context.Context, _ signal.Receiver, event signal.Event) error {
		assert.Equal(t, firstKey, event.DeliveryID)
		return nil
	})
	require.NoError(t, err)
	require.True(t, result.Attempted)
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
	record := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Hookglass test",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))
	require.NoError(t, s.Ping(ctx, record.ID, ""))

	sender := notification.NewSender("integration")
	for range 2 {
		result, err := signal.DeliverNext(ctx, s, sender.Send)
		require.NoError(t, err)
		require.True(t, result.Attempted)
		require.Equal(t, receiver.ID, result.ReceiverID)
		require.NoError(t, result.Failure)
	}
	result, err := signal.DeliverNext(ctx, s, sender.Send)
	require.NoError(t, err)
	assert.False(t, result.Attempted)
}

func TestConcurrentReports(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Concurrent reports")), 20*time.Second)
	defer cancel()
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Receiver", Kind: signal.ReceiverWebhook})
	record := createSignal(t, s, ctx, signal.SaveRequest{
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
	record := createSignal(t, s, ctx, signal.SaveRequest{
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
		_, err := signal.DeliverNext(ctx, s, func(ctx context.Context, _ signal.Receiver, _ signal.Event) error {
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
	// Muting and deletion must commit while the network send is still blocked.
	select {
	case err := <-mutated:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("receiver mutation blocked behind external delivery")
	}
	unblock()
	select {
	case err := <-delivered:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("delivery did not finish")
	}
	var cancelled, attempts int
	require.NoError(t, s.db.QueryRow(ctx, `
SELECT count(*) FILTER (WHERE status = 'cancelled'), coalesce(sum(attempts), 0)
FROM notification_deliveries WHERE receiver_id = $1
`, receiver.ID).Scan(&cancelled, &attempts))
	assert.Equal(t, 2, cancelled)
	assert.Zero(t, attempts, "a stale completion must not replace cancellation history")
	result, err := signal.DeliverNext(ctx, s, func(context.Context, signal.Receiver, signal.Event) error { return nil })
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

func TestSharedReceiverDeliveryOrdering(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Shared receiver"))
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Shared", Kind: signal.ReceiverWebhook})
	first := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "First",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	second := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Second",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, first.ID, ""))
	require.NoError(t, s.Ping(ctx, first.ID, ""))
	require.NoError(t, s.Fail(ctx, second.ID, ""))

	claim, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, claim)
	require.Equal(t, first.ID, claim.Event.SignalID)
	require.Equal(t, signal.EventMissing, claim.Event.Kind)

	other, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.Nil(t, other, "an in-flight receiver is isolated across signals")

	blocked, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.Nil(t, blocked)
	result, err := s.CompleteDelivery(ctx, claim, errors.New("temporary failure"))
	require.NoError(t, err)
	require.Equal(t, signal.DeliveryRetrying, result.Status)
	// Another signal can use the receiver while the first waits for its retry.
	other, err = s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, other)
	assert.Equal(t, second.ID, other.Event.SignalID)
	result, err = s.CompleteDelivery(ctx, other, nil)
	require.NoError(t, err)
	require.True(t, result.Attempted)
	blocked, err = s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.Nil(t, blocked, "a delayed retry must block the same signal's restoration")

	_, err = s.db.Exec(ctx, `UPDATE deliveries SET next_attempt = now() - interval '1 second' WHERE event_id = $1`, claim.EventID)
	require.NoError(t, err)
	retry, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, retry)
	assert.Equal(t, claim.Event.DeliveryID, retry.Event.DeliveryID)
	assert.NotEqual(t, claim.Token, retry.Token)
	result, err = s.CompleteDelivery(ctx, retry, nil)
	require.NoError(t, err)
	require.True(t, result.Attempted)
	assert.Equal(t, 2, result.Attempt)
	recovery, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, recovery)
	assert.Equal(t, first.ID, recovery.Event.SignalID)
	assert.Equal(t, signal.EventRestored, recovery.Event.Kind)
	result, err = s.CompleteDelivery(ctx, recovery, nil)
	require.NoError(t, err)
	require.True(t, result.Attempted)
}

func TestStaleDeliveryCompletion(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx := scoped(t, "admin", createGroup(t, s, "Lease fencing"))
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Receiver", Kind: signal.ReceiverWebhook})
	record := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Backup",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))
	first, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, first)

	_, err = s.db.Exec(ctx, `UPDATE deliveries SET lease_expires_at = now() - interval '1 second'`)
	require.NoError(t, err)
	result, err := s.CompleteDelivery(ctx, first, nil)
	require.NoError(t, err)
	assert.False(t, result.Attempted, "an expired lease cannot acknowledge a delivery")

	second, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.Equal(t, first.Event.DeliveryID, second.Event.DeliveryID)
	assert.NotEqual(t, first.Token, second.Token)
	result, err = s.CompleteDelivery(ctx, first, errors.New("stale failure"))
	require.NoError(t, err)
	assert.False(t, result.Attempted)
	result, err = s.CompleteDelivery(ctx, second, nil)
	require.NoError(t, err)
	require.True(t, result.Attempted)
	assert.Equal(t, signal.DeliveryDelivered, result.Status)
	assert.Equal(t, 1, result.Attempt)
	result, err = s.CompleteDelivery(ctx, second, nil)
	require.NoError(t, err)
	assert.False(t, result.Attempted, "repeated acknowledgement must be harmless")
}

func TestManualRetryWaitsForActiveAssignmentLease(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	s.retryPolicy.MaxAttempts = 1
	ctx := scoped(t, "admin", createGroup(t, s, "Manual retry"))
	receiver := createReceiver(t, s, ctx, signal.Receiver{Name: "Receiver", Kind: signal.ReceiverWebhook})
	record := createSignal(t, s, ctx, signal.SaveRequest{
		Title:         "Backup",
		ExpectedEvery: time.Hour,
		Receivers:     []string{receiver.ID},
	})
	require.NoError(t, s.Fail(ctx, record.ID, ""))
	old, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, old)
	result, err := s.CompleteDelivery(ctx, old, errors.New("failed"))
	require.NoError(t, err)
	require.Equal(t, signal.DeliveryExhausted, result.Status)
	page, err := s.History(ctx, signal.HistoryQuery{Kind: "notification"})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)

	require.NoError(t, s.Ping(ctx, record.ID, ""))
	active, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, active)
	require.Equal(t, signal.EventRestored, active.Event.Kind)
	require.NoError(t, s.RetryDelivery(ctx, page.Entries[0].ID))
	blocked, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.Nil(t, blocked)
	deadline, err := s.NextDeliveryDeadline(ctx)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(deliveryLeaseDuration), deadline, 2*time.Second)

	result, err = s.CompleteDelivery(ctx, active, nil)
	require.NoError(t, err)
	require.True(t, result.Attempted)
	retry, err := s.ClaimDelivery(ctx)
	require.NoError(t, err)
	require.NotNil(t, retry)
	assert.Equal(t, old.Event.DeliveryID, retry.Event.DeliveryID)
	result, err = s.CompleteDelivery(ctx, retry, nil)
	require.NoError(t, err)
	assert.Equal(t, 2, result.Attempt)
}

// A slow shared receiver cannot occupy every dispatcher worker, even across replicas.
func TestReceiverIsolationUnderSaturation(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ctx, cancel := context.WithTimeout(scoped(t, "admin", createGroup(t, s, "Receiver isolation")), 10*time.Second)
	defer cancel()
	slow := createReceiver(t, s, ctx, signal.Receiver{Name: "Slow", Kind: signal.ReceiverWebhook})
	fast := createReceiver(t, s, ctx, signal.Receiver{Name: "Fast", Kind: signal.ReceiverWebhook})
	for i := range 6 {
		record := createSignal(t, s, ctx, signal.SaveRequest{Title: fmt.Sprintf("Slow %d", i), ExpectedEvery: time.Hour, Receivers: []string{slow.ID}})
		require.NoError(t, s.Fail(ctx, record.ID, ""))
	}
	record := createSignal(t, s, ctx, signal.SaveRequest{Title: "Fast", ExpectedEvery: time.Hour, Receivers: []string{fast.ID}})
	require.NoError(t, s.Fail(ctx, record.ID, ""))

	slowStarted := make(chan struct{}, 6)
	fastStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	send := func(ctx context.Context, receiver signal.Receiver, _ signal.Event) error {
		if receiver.ID == fast.ID {
			fastStarted <- struct{}{}
			return nil
		}
		slowStarted <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	done := make(chan struct{}, 2)
	for range 2 {
		go func() { signal.RunDispatcher(ctx, s, s, send, slog.Default(), 2, nil); done <- struct{}{} }()
	}
	select {
	case <-slowStarted:
	case <-ctx.Done():
		t.Fatal("slow delivery did not start")
	}
	select {
	case <-fastStarted:
	case <-ctx.Done():
		t.Fatal("unrelated receiver was blocked by the saturated receiver")
	}
	select {
	case <-slowStarted:
		t.Fatal("multiple attempts to the same receiver ran concurrently")
	default:
	}
	cancel()
	once.Do(func() { close(release) })
	<-done
	<-done
}
