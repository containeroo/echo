package signal

import (
	"context"
	"time"
)

// DeliveryAttemptTimeout bounds the time available for rendering and sending after a lease is acquired.
const DeliveryAttemptTimeout = 20 * time.Second

// DeliveryClaim contains the prepared notification and the token fencing its current lease.
type DeliveryClaim struct {
	// EventID identifies the durable queue event.
	EventID int64
	// Token uniquely identifies this claim, not the delivery itself.
	Token string
	// Recovered indicates that this claim replaced an expired lease.
	Recovered bool
	// Receiver contains the resolved settings for this attempt.
	Receiver Receiver
	// Event contains the notification context and stable delivery ID.
	Event Event
	// PreparationError prevents sending when settings or credentials cannot be resolved.
	PreparationError error
	// UsedSecrets indicates that sender errors may contain resolved credentials.
	UsedSecrets bool
	// StartedAt measures the duration of preparation and sending.
	StartedAt time.Time
	// SendDeadline bounds the send independently of the database lease clock.
	SendDeadline time.Time
}

// DeliveryQueue separates durable claims and acknowledgements from external delivery.
type DeliveryQueue interface {
	// ClaimDelivery returns nil when no notification is eligible.
	ClaimDelivery(context.Context) (*DeliveryClaim, error)
	// CompleteDelivery records a result only while the claim still owns the queue row.
	CompleteDelivery(context.Context, *DeliveryClaim, error) (DeliveryResult, error)
}

// DeliverNext claims, sends outside the repository transaction and acknowledges one notification.
func DeliverNext(ctx context.Context, q DeliveryQueue, send func(context.Context, Receiver, Event) error) (DeliveryResult, error) {
	claim, err := q.ClaimDelivery(ctx)
	if err != nil {
		return DeliveryResult{}, operationError("claim delivery", err)
	}
	if claim == nil {
		return DeliveryResult{}, nil
	}

	failure := sendClaim(ctx, claim, send)
	if err := ctx.Err(); err != nil {
		// The remote destination may have accepted the send; leave the lease for recovery.
		return DeliveryResult{}, err
	}

	result, err := q.CompleteDelivery(ctx, claim, failure)
	return result, operationError("complete delivery", err)
}

// sendClaim skips an unprepared or expired claim and bounds external I/O by its send deadline.
func sendClaim(ctx context.Context, claim *DeliveryClaim, send func(context.Context, Receiver, Event) error) error {
	if claim.PreparationError != nil {
		return claim.PreparationError
	}
	attempt, cancel := context.WithDeadline(ctx, claim.SendDeadline)
	defer cancel()
	if err := attempt.Err(); err != nil {
		return err
	}

	return send(attempt, claim.Receiver, claim.Event)
}
