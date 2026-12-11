package signal

import "context"

// Signals returns the signals visible in the current scope.
func (s *Service) Signals(ctx context.Context) ([]Record, error) {
	return s.repository.Signals(ctx)
}

// Signal loads one authorized signal.
func (s *Service) Signal(ctx context.Context, id string) (Record, error) {
	return s.repository.Signal(ctx, id)
}

// SignalByPath resolves an authorized browser signal identifier.
func (s *Service) SignalByPath(ctx context.Context, path string) (Record, error) {
	return s.repository.SignalByPath(ctx, path)
}

// Receivers returns receiver metadata visible in the current scope.
func (s *Service) Receivers(ctx context.Context) ([]ReceiverMetadata, error) {
	return s.repository.Receivers(ctx)
}

// ReceiverMetadata returns one receiver without its sensitive settings.
func (s *Service) ReceiverMetadata(ctx context.Context, id string) (ReceiverMetadata, error) {
	return s.repository.ReceiverMetadata(ctx, id)
}

// Receiver loads editable receiver settings after repository authorization.
func (s *Service) Receiver(ctx context.Context, id string) (Receiver, error) {
	return s.repository.Receiver(ctx, id)
}

// ReceiverByPath resolves an editable receiver within its owning scope.
func (s *Service) ReceiverByPath(ctx context.Context, path string) (Receiver, error) {
	return s.repository.ReceiverByPath(ctx, path)
}

// Events returns the authorized recent signal events.
func (s *Service) Events(ctx context.Context) ([]Event, error) {
	return s.repository.Events(ctx)
}

// EventsForSignal returns recent events for the selected signal.
func (s *Service) EventsForSignal(ctx context.Context, id string) ([]Event, error) {
	return s.repository.EventsForSignal(ctx, id)
}

// History returns the authorized operational timeline.
func (s *Service) History(ctx context.Context, query HistoryQuery) (HistoryPage, error) {
	return s.repository.History(ctx, query)
}

// Availability returns measured signal coverage.
func (s *Service) Availability(ctx context.Context, id string) (Availability, error) {
	return s.repository.Availability(ctx, id)
}

// RetryDelivery requeues an exhausted notification in its authorized scope.
func (s *Service) RetryDelivery(ctx context.Context, id int64) error {
	return s.repository.RetryDelivery(ctx, id)
}

// SetSignalReceiverEnabled validates the identifiers and updates one receiver assignment.
func (s *Service) SetSignalReceiverEnabled(ctx context.Context, id, receiver string, enabled bool) error {
	if err := validateID(id); err != nil {
		return err
	}
	if err := validateID(receiver); err != nil {
		return err
	}
	return s.repository.SetSignalReceiverEnabled(ctx, id, receiver, enabled)
}

// DeleteSignal removes a signal and its associated monitoring state.
func (s *Service) DeleteSignal(ctx context.Context, id string) error {
	return s.repository.DeleteSignal(ctx, id)
}

// DeleteReceiver removes a receiver from its owning scope.
func (s *Service) DeleteReceiver(ctx context.Context, id string) error {
	return s.repository.DeleteReceiver(ctx, id)
}

// MoveSignal transfers a signal and its eligible receiver assignments atomically.
func (s *Service) MoveSignal(ctx context.Context, actor, source, destination, id string, receivers []string) error {
	return s.repository.MoveSignal(ctx, actor, source, destination, id, receivers)
}

// Service implements the application contract without exposing credential resolution.
var _ Operations = (*Service)(nil)

// ReportExecution validates and persists an incoming execution report.
func (s *Service) ReportExecution(ctx context.Context, address, token string, report RunReport) error {
	if err := report.Validate(); err != nil {
		return err
	}
	if err := s.repository.ReportExecution(ctx, address, token, report); err != nil {
		return err
	}
	switch report.Action {
	case RunStart:
		s.metrics.RecordReport(ReportStart)
	case RunHeartbeat:
		s.metrics.RecordReport(ReportHeartbeat)
	case RunProgress:
		s.metrics.RecordReport(ReportProgress)
	case RunSuccess:
		s.metrics.RecordReport(ReportPing)
	case RunFailure:
		s.metrics.RecordReport(ReportFailure)
	}
	return nil
}

// ExecutionHistory returns the authorized execution history for a signal.
func (s *Service) ExecutionHistory(ctx context.Context, id, window string) (ExecutionHistory, error) {
	return s.repository.ExecutionHistory(ctx, id, window)
}
