package ingestion

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestQueueCommitBoundary(t *testing.T) {
	t.Parallel()
	config := DefaultConfig()
	config.Size = 2
	config.Workers = 1
	config.Delay = 100 * time.Millisecond
	started := make(chan []Ping, 1)
	release := make(chan struct{})
	queue, err := New(config, func(ctx context.Context, pings []Ping) Result {
		started <- append([]Ping(nil), pings...)
		select {
		case <-release:
		case <-ctx.Done():
			return failedResult(len(pings), ctx.Err())
		}
		return Result{Errors: make([]error, len(pings)), Committed: len(pings)}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	var once sync.Once
	defer once.Do(func() { close(release) })
	outcomes := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		go func() { outcomes <- queue.Submit(context.Background(), Ping{Address: id}) }()
	}
	select {
	case batch := <-started:
		if len(batch) != 2 {
			t.Fatalf("got %d requests, want 2", len(batch))
		}
	case <-time.After(time.Second):
		t.Fatal("batch not collected")
	}
	select {
	case err := <-outcomes:
		t.Fatalf("acknowledged before commit: %v", err)
	default:
	}
	once.Do(func() { close(release) })
	for range 2 {
		select {
		case err := <-outcomes:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("missing acknowledgement")
		}
	}
}

func TestQueueOverloadAndDrain(t *testing.T) {
	t.Parallel()
	config := DefaultConfig()
	config.Size = 1
	config.QueueSize = 1
	config.Workers = 1
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	queue, err := New(config, func(ctx context.Context, pings []Ping) Result {
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return failedResult(len(pings), ctx.Err())
		}
		return Result{Errors: make([]error, len(pings)), Committed: len(pings)}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	var once sync.Once
	defer once.Do(func() { close(release) })
	outcomes := make(chan error, 2)
	go func() { outcomes <- queue.Submit(context.Background(), Ping{Address: "first"}) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker not started")
	}
	go func() { outcomes <- queue.Submit(context.Background(), Ping{Address: "second"}) }()
	deadline := time.After(time.Second)
	for len(queue.pending) != 1 {
		select {
		case <-deadline:
			t.Fatal("queue not filled")
		case <-time.After(time.Millisecond):
		}
	}
	if err := queue.Submit(context.Background(), Ping{Address: "third"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected overload, got %v", err)
	}
	once.Do(func() { close(release) })
	queue.Close()
	for range 2 {
		select {
		case err := <-outcomes:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("drain lost request")
		}
	}
	if err := queue.Submit(context.Background(), Ping{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected closed queue, got %v", err)
	}
}

func TestQueueCallerCancellation(t *testing.T) {
	t.Parallel()
	config := DefaultConfig()
	config.Size = 1
	config.Workers = 1
	started := make(chan struct{})
	release := make(chan struct{})
	committed := make(chan struct{})
	queue, err := New(config, func(ctx context.Context, pings []Ping) Result {
		if pings[0].Address == "next" {
			return failedResult(1, ErrUnavailable)
		}
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return failedResult(len(pings), ctx.Err())
		}
		close(committed)
		return Result{Errors: make([]error, len(pings)), Committed: len(pings)}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	var once sync.Once
	defer once.Do(func() { close(release) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	outcome := make(chan error, 1)
	go func() { outcome <- queue.Submit(ctx, Ping{Address: "cancelled"}) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker not started")
	}
	cancel()
	select {
	case err := <-outcome:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("caller did not cancel")
	}
	// A later caller must never receive the canceled request's pending reply.
	next := make(chan error, 1)
	go func() { next <- queue.Submit(t.Context(), Ping{Address: "next"}) }()
	deadline := time.After(time.Second)
	for len(queue.pending) == 0 {
		select {
		case <-deadline:
			t.Fatal("second request not admitted")
		case <-time.After(time.Millisecond):
		}
	}
	once.Do(func() { close(release) })
	if err := <-next; !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unexpected second reply: %v", err)
	}
	queue.Close()
	select {
	case <-committed:
	default:
		t.Fatal("caller cancellation rolled back admitted work")
	}
}

func TestQueueProcessingError(t *testing.T) {
	t.Parallel()
	config := DefaultConfig()
	config.Size = 1
	config.Workers = 1
	failure := errors.New("commit failed")
	queue, err := New(config, func(_ context.Context, pings []Ping) Result { return failedResult(len(pings), failure) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	if err := queue.Submit(context.Background(), Ping{}); !errors.Is(err, failure) {
		t.Fatalf("expected persistence error, got %v", err)
	}
}

func TestConfigValidation(t *testing.T) {
	t.Parallel()
	config := DefaultConfig()
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	config.Size = 32
	config.QueueSize = 16
	if err := config.Validate(); err == nil {
		t.Fatal("accepted undersized queue")
	}
}

func TestCollectionTimerReuse(t *testing.T) {
	t.Parallel()
	config := DefaultConfig()
	config.Size = 2
	config.Delay = 20 * time.Millisecond
	q := &Queue{config: config, window: config.Delay, pending: make(chan request, 1)}
	timer := time.NewTimer(config.Delay)
	timer.Stop()
	defer timer.Stop()
	batch := make([]request, 0, config.Size)

	q.pending <- request{ping: Ping{Address: "second"}}
	batch = q.collect(context.Background(), append(batch[:0], request{queuedAt: time.Now(), ping: Ping{Address: "first"}}), timer)
	if len(batch) != 2 {
		t.Fatalf("got %d requests, want 2", len(batch))
	}
	clear(batch)

	// Let the former deadline elapse before collecting a partial batch.
	time.Sleep(config.Delay)
	started := time.Now()
	batch = q.collect(context.Background(), append(batch[:0], request{queuedAt: time.Now(), ping: Ping{Address: "third"}}), timer)
	if len(batch) != 1 || batch[0].ping.Address != "third" {
		t.Fatalf("unexpected partial batch: %v", batch)
	}
	if time.Since(started) < config.Delay/2 {
		t.Fatal("collection returned before the new deadline")
	}
}

func TestStreamingCompletion(t *testing.T) {
	t.Parallel()

	streamed := errors.New("streamed")
	final := errors.New("final")
	q := Queue{
		process: func(_ context.Context, _ []Ping, complete func(int, error)) Result {
			complete(-1, nil)
			complete(2, nil)
			complete(1, streamed)
			complete(1, nil)
			return Result{Errors: []error{final, nil}}
		},
	}
	first := make(chan error, 3)
	second := make(chan error, 3)
	batch := []request{{result: first}, {result: second}}
	q.execute(t.Context(), batch, make([]Ping, len(batch)))

	if len(first) != 1 || <-first != final {
		t.Fatal("expected one final reply")
	}
	if len(second) != 1 || <-second != streamed {
		t.Fatal("expected only the first streamed reply")
	}
}

func BenchmarkQueueSubmit(b *testing.B) {
	config := DefaultConfig()
	config.Size = 1
	config.Workers = 1
	result := Result{Errors: []error{nil}, Committed: 1}
	q, err := New(config, func(context.Context, []Ping) Result {
		return result
	}, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer q.Close()
	b.ReportAllocs()
	for b.Loop() {
		if err := q.Submit(b.Context(), Ping{Address: "benchmark"}); err != nil {
			b.Fatal(err)
		}
	}
}
