package metrics

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/signal"
)

// InstrumentSender wraps queued notification sends with outcome and latency metrics.
func (r *Registry) InstrumentSender(send func(context.Context, signal.Receiver, signal.Event) error) func(context.Context, signal.Receiver, signal.Event) error {
	if !r.isEnabled() {
		return send
	}
	return func(ctx context.Context, receiver signal.Receiver, event signal.Event) error {
		started := time.Now()
		err := send(ctx, receiver, event)
		r.recordNotification(receiver.Kind, sourceQueued, started, err)
		return err
	}
}

// InstrumentTestSender wraps manual notification sends separately from queued work.
func (r *Registry) InstrumentTestSender(send func(context.Context, signal.Receiver, signal.EventKind) error) func(context.Context, signal.Receiver, signal.EventKind) error {
	if !r.isEnabled() {
		return send
	}
	return func(ctx context.Context, receiver signal.Receiver, kind signal.EventKind) error {
		started := time.Now()
		err := send(ctx, receiver, kind)
		r.recordNotification(receiver.Kind, sourceTest, started, err)
		return err
	}
}

// recordNotification records one completed sender call using bounded label values.
func (r *Registry) recordNotification(kind signal.ReceiverKind, source notificationSource, started time.Time, err error) {
	label := receiverKindLabel(kind)
	r.notificationAttempts.WithLabelValues(label, string(source), string(notificationResult(err))).Inc()
	r.notificationDuration.WithLabelValues(label, string(source)).Observe(time.Since(started).Seconds())
}

// notificationSource distinguishes queued work from explicit tests.
type notificationSource string

const (
	// sourceQueued identifies durable notification work.
	sourceQueued notificationSource = "queued"
	// sourceTest identifies manual receiver tests.
	sourceTest notificationSource = "test"
)

// notificationOutcome describes the result of a sender call.
type notificationOutcome string

const (
	// outcomeSuccess identifies a successful sender call.
	outcomeSuccess notificationOutcome = "success"
	// outcomeError identifies a failed sender call.
	outcomeError notificationOutcome = "error"
)

// notificationResult classifies the sender result without exposing errors as labels.
func notificationResult(err error) notificationOutcome {
	if err != nil {
		return outcomeError
	}
	return outcomeSuccess
}

// receiverKindLabel bounds the label vocabulary even for unknown adapter kinds.
func receiverKindLabel(kind signal.ReceiverKind) string {
	if kind.Valid() {
		return string(kind)
	}
	return "unknown"
}
