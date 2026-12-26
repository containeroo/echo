package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
	"github.com/jackc/pgx/v5"
)

// ResourceTransaction admits new resources and imports their activity atomically.
// It is a trusted internal storage operation, not a browser or reporting API.
type ResourceTransaction struct {
	// store owns encryption and validation policy.
	store *Store
	// tx holds the organization lock for the lifetime of the operation.
	tx pgx.Tx
	// created tracks signals admitted by this transaction, never existing signals.
	created map[string]struct{}
}

// WithResourceTransaction runs a trusted resource admission under the organization lock.
// The callback must not retain the transaction or use it concurrently.
func (s *Store) WithResourceTransaction(ctx context.Context, apply func(*ResourceTransaction) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockOrganization(ctx, tx); err != nil {
			return err
		}

		return apply(&ResourceTransaction{store: s, tx: tx, created: make(map[string]struct{})})
	})
}

// QueryRow reads resource identities within the same admission transaction.
func (r *ResourceTransaction) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	return r.tx.QueryRow(ctx, query, args...)
}

// CreateGroup admits a new group using shared resource persistence.
func (r *ResourceTransaction) CreateGroup(ctx context.Context, name string) (string, error) {
	return persistGroup(ctx, r.tx, "", name)
}

// CreateReceiver admits a validated new receiver using the encrypted persistence path.
func (r *ResourceTransaction) CreateReceiver(ctx context.Context, groupID string, receiver signal.Receiver) (string, error) {
	if receiver.ID != "" || len(receiver.IconData) != 0 {
		return "", errors.New("expected a new receiver without custom artwork")
	}

	if err := signal.ValidateReceiverPreferences(receiver, r.store.icons); err != nil {
		return "", err
	}

	return r.store.persistReceiver(ctx, r.tx, groupID, receiver, "")
}

// CreateSignal validates and admits a new signal, enabling historical report imports for it.
func (r *ResourceTransaction) CreateSignal(ctx context.Context, groupID string, record signal.SaveRequest) (string, error) {
	if record.ID != "" {
		return "", errors.New("expected a new signal")
	}

	if err := signal.ValidateSignal(record); err != nil {
		return "", err
	}

	id, err := r.store.persistSignal(ctx, r.tx, groupID, record, signalReplace)
	if err == nil {
		r.created[id] = struct{}{}
	}
	return id, err
}

// ReportAt imports a validated report for a signal created in this transaction.
func (r *ResourceTransaction) ReportAt(ctx context.Context, id string, report protocol.RunReport, at time.Time) error {
	if err := report.Validate(); err != nil {
		return err
	}

	state, err := r.createdState(ctx, id)
	if err != nil {
		return err
	}

	if !state.failureMessages {
		report.FailureMessage = ""
	}
	if !state.successSummaries {
		report.ExecutionSummary = ""
	}
	return applyRunReport(ctx, r.tx, &state, report, at.Truncate(time.Microsecond))
}

// PauseAt imports a monitoring suspension for a signal created in this transaction.
func (r *ResourceTransaction) PauseAt(ctx context.Context, id string, request signal.PauseRequest, at time.Time) error {
	if err := request.Validate(); err != nil {
		return err
	}

	state, err := r.createdState(ctx, id)
	if err != nil {
		return err
	}

	return pauseSignal(ctx, r.tx, &state, request, at.Truncate(time.Microsecond))
}

// createdState prevents historical imports from changing pre-existing resources.
func (r *ResourceTransaction) createdState(ctx context.Context, id string) (reportState, error) {
	if _, ok := r.created[id]; !ok {
		return reportState{}, errors.New("historical imports require a newly created signal")
	}
	return readReportState(ctx, r.tx, id)
}
