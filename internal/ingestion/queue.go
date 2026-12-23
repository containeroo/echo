package ingestion

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	// sparseBatchDivisor defines the sparse batch divisor.
	sparseBatchDivisor = 8
	// windowAdjustmentFactor defines the window adjustment factor.
	windowAdjustmentFactor = 2
	// denseBatchDivisor defines the dense batch divisor.
	denseBatchDivisor = 2
)

var (
	// errInvalidQueueConfiguration indicates that enabled ingestion configuration and processor are required.
	errInvalidQueueConfiguration = errors.New("enabled ingestion configuration and processor are required")

	// errInvalidProcessorResult indicates that invalid ingestion processor result.
	errInvalidProcessorResult = errors.New("invalid ingestion processor result")
)

const (
	// batchTimeout bounds database work for a collected batch, including fallbacks.
	batchTimeout = 5 * time.Second
	// drainTimeout bounds graceful draining before workers are canceled.
	drainTimeout = 10 * time.Second
)

// ErrUnavailable indicates that the queue cannot accept another request.
var ErrUnavailable = errors.New("ingestion queue unavailable")

// Ping contains the public address and credential of one ordinary success report.
type Ping struct {
	// Address is a permanent signal identifier or ping alias.
	Address string
	// Token is the credential supplied by the sender.
	Token string
}

// Result describes one processing attempt, in the order of its input requests.
type Result struct {
	// Errors contains one outcome per request; nil means its transaction committed.
	Errors []error
	// Committed counts pings committed together in the shared fast-path transaction.
	Committed int
	// Fallback counts requests sent to the existing synchronous report path.
	Fallback int
	// FallbackReasons attributes each synchronous request to its initial routing decision.
	FallbackReasons FallbackCounts
}

// Processor persists the requests and returns only after all outcomes are known.
// The input slice is borrowed for the call and must not be retained or modified.
type Processor func(context.Context, []Ping) Result

// StreamingProcessor can acknowledge individual requests after their durable result is known.
// It must call complete synchronously, at most once per index, and return all final outcomes.
type StreamingProcessor func(context.Context, []Ping, func(int, error)) Result

// Observer records bounded queue and processing metrics without request identity.
type Observer interface {
	// ObserveQueueWait records how long a request waited before processing.
	ObserveQueueWait(time.Duration)
	// ObserveBatch records the size, fast-path commits, fallbacks, errors and duration.
	ObserveBatch(int, Result, time.Duration)
	// Reject counts a request refused before admission.
	Reject()
}

// request keeps the response channel independent of the HTTP request lifetime.
type request struct {
	// ping is the report to persist.
	ping Ping
	// queuedAt marks the admission time.
	queuedAt time.Time
	// result is buffered so a disconnected client cannot block a worker.
	result chan error
}

// Queue collects requests and owns a fixed number of processing goroutines.
type Queue struct {
	// config bounds collection and concurrency.
	config Config
	// process persists a complete batch.
	process StreamingProcessor
	// observer is optional instrumentation.
	observer Observer
	// pending contains admitted requests not yet collected by a worker.
	pending chan request
	// replies reuses empty response channels after the caller consumes the only reply.
	replies sync.Pool
	// collection keeps workers from splitting one burst across several partial batches.
	collection sync.Mutex
	// window is the current collection budget, guarded by collection.
	window time.Duration
	// mu serializes admission against shutdown and channel closure.
	mu sync.Mutex
	// closed prevents admission after shutdown starts.
	closed bool
	// cancel stops database processing if the graceful drain expires.
	cancel context.CancelFunc
	// done closes after all workers exit.
	done chan struct{}
	// closeOnce makes concurrent Close calls safe.
	closeOnce sync.Once
}

// New starts an explicitly enabled batcher; the owner must close it before closing storage.
func New(config Config, process Processor, observer Observer) (*Queue, error) {
	if process == nil {
		return nil, errInvalidQueueConfiguration
	}
	return NewStreaming(config, func(ctx context.Context, pings []Ping, _ func(int, error)) Result {
		return process(ctx, pings)
	}, observer)
}

// NewStreaming starts a queue whose processor may publish committed outcomes independently.
func NewStreaming(config Config, process StreamingProcessor, observer Observer) (*Queue, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	if config.Size == 0 || process == nil {
		return nil, errInvalidQueueConfiguration
	}

	ctx, cancel := context.WithCancel(context.Background())
	q := &Queue{
		config:   config,
		window:   config.Delay,
		process:  process,
		observer: observer,
		pending:  make(chan request, config.QueueSize),
		replies:  sync.Pool{New: func() any { return make(chan error, 1) }},
		cancel:   cancel,
		done:     make(chan struct{}),
	}

	var workers sync.WaitGroup
	for range config.Workers {
		workers.Go(func() { q.run(ctx) })
	}

	go func() {
		workers.Wait()
		close(q.done)
	}()

	return q, nil
}

// Submit admits without blocking on queue capacity and waits for durable completion or caller cancellation.
func (q *Queue) Submit(ctx context.Context, ping Ping) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	req := request{ping: ping, queuedAt: time.Now(), result: q.replies.Get().(chan error)}
	if err := q.admit(ctx, req); err != nil {
		q.replies.Put(req.result)
		return err
	}

	// After admission, caller cancellation cannot roll back a batch shared with other clients.
	select {
	case err := <-req.result:
		q.replies.Put(req.result)
		return err
	case <-ctx.Done():
		// The worker may still send a result. Leave this channel for garbage collection.
		return ctx.Err()
	}
}

// admit serializes channel sends against Close and rejects overload immediately.
func (q *Queue) admit(ctx context.Context, req request) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	if !q.closed {
		select {
		case q.pending <- req:
			return nil
		default:
		}
	}

	if q.observer != nil {
		q.observer.Reject()
	}

	return ErrUnavailable
}

// Close rejects new work, drains queued requests and cancels remaining database work at the deadline.
func (q *Queue) Close() {
	if q == nil {
		return
	}

	q.closeOnce.Do(func() {
		q.mu.Lock()
		q.closed = true
		close(q.pending)
		q.mu.Unlock()
		timer := time.NewTimer(drainTimeout)
		defer timer.Stop()
		select {
		case <-q.done:
		case <-timer.C:
			q.cancel()
			<-q.done
		}
		q.cancel()
	})
}

// run collects bounded batches until admission is closed and the queue is drained.
func (q *Queue) run(ctx context.Context) {
	batch := make([]request, 0, q.config.Size)
	pings := make([]Ping, q.config.Size)

	// NewTimer starts immediately. Keep it idle until a batch needs more requests.
	timer := time.NewTimer(q.config.Delay)
	timer.Stop()

	for {
		batch = q.nextBatch(ctx, batch[:0], timer)
		if len(batch) == 0 {
			return
		}

		q.execute(ctx, batch, pings[:len(batch)])
		// Do not retain request credentials or completion channels while idle.
		clear(batch)
		clear(pings[:len(batch)])
	}
}

// nextBatch lets one worker fill a batch while other workers persist previous batches.
func (q *Queue) nextBatch(ctx context.Context, batch []request, timer *time.Timer) []request {
	q.collection.Lock()
	defer q.collection.Unlock()

	first, ok := <-q.pending
	if !ok {
		return nil
	}

	batch = q.collect(ctx, append(batch, first), timer)
	q.adjustWindow(len(batch))

	return batch
}

// adjustWindow shortens sparse batches and restores the configured budget as traffic grows.
func (q *Queue) adjustWindow(size int) {
	// Between the sparse and busy thresholds, keep the current window.
	switch {
	case size == q.config.Size:
		// A full batch restores the entire configured window for the next batch.
		q.window = q.config.Delay

	case size <= q.config.Size/sparseBatchDivisor:
		// At most one-eighth full, halve the window. Keep at least the
		// larger of MinBatchDelay and one-eighth of the configured delay.
		q.window = max(MinBatchDelay, q.config.Delay/sparseBatchDivisor, q.window/windowAdjustmentFactor)

	case size >= q.config.Size/denseBatchDivisor:
		// At half capacity (rounded down) or above, double the window up to the configured delay.
		q.window = min(q.config.Delay, q.window*windowAdjustmentFactor)
	}
}

// collect drains the current backlog before spending any remaining time on new arrivals.
func (q *Queue) collect(ctx context.Context, batch []request, timer *time.Timer) []request {
	// The collection lock makes this worker the only reader of pending.
	ready := min(len(q.pending), q.config.Size-len(batch))
	for range ready {
		batch = append(batch, <-q.pending)
	}

	if len(batch) == q.config.Size {
		return batch
	}

	// Time spent in the queue counts against the first request's batching window.
	remaining := q.window - time.Since(batch[0].queuedAt)
	if remaining <= 0 {
		return batch
	}

	// Arm the timer only for the remaining wait. Stop it even if the batch fills early.
	timer.Reset(remaining)
	defer timer.Stop()

	for len(batch) < q.config.Size {
		select {
		case <-ctx.Done():
			return batch
		case <-timer.C:
			return batch
		case req, ok := <-q.pending:
			if !ok {
				return batch
			}
			batch = append(batch, req)
		}
	}
	return batch
}

// execute delivers one result per admitted request, even if its caller disconnected.
func (q *Queue) execute(ctx context.Context, batch []request, pings []Ping) {
	started := time.Now()
	for i, req := range batch {
		pings[i] = req.ping
		if q.observer != nil {
			q.observer.ObserveQueueWait(started.Sub(req.queuedAt))
		}
	}

	complete := func(index int, err error) {
		if index < 0 || index >= len(batch) {
			return
		}
		batch[index].complete(err)
	}

	result := q.processBatch(ctx, pings, complete)
	if q.observer != nil {
		q.observer.ObserveBatch(len(batch), result, time.Since(started))
	}

	for i, err := range result.Errors {
		batch[i].complete(err)
	}
}

// complete consumes the worker's channel reference so final results cannot repeat a streamed reply.
func (r *request) complete(err error) {
	if r.result == nil {
		return
	}
	r.result <- err
	r.result = nil
}

// processBatch prevents canceled shutdown work from reaching storage and bounds each processing attempt.
func (q *Queue) processBatch(ctx context.Context, pings []Ping, complete func(int, error)) Result {
	if err := ctx.Err(); err != nil {
		return failedResult(len(pings), err)
	}

	batchCtx, cancel := context.WithTimeout(ctx, batchTimeout)
	defer cancel()

	result := q.process(batchCtx, pings, complete)
	if len(result.Errors) != len(pings) {
		return failedResult(len(pings), errInvalidProcessorResult)
	}

	return result
}

// failedResult gives each request the same failure without acknowledging any of them.
func failedResult(size int, err error) Result {
	result := Result{Errors: make([]error, size)}
	for i := range result.Errors {
		result.Errors[i] = err
	}

	return result
}
