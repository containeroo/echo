package signal

import "context"

// SetSignalReceiverEnabled validates the identifiers and updates one receiver assignment.
func (s *Service) SetSignalReceiverEnabled(ctx context.Context, id, receiver string, enabled bool) error {
	if err := validateID(id); err != nil {
		return err
	}
	if err := validateID(receiver); err != nil {
		return err
	}
	return s.serviceOperations.SetSignalReceiverEnabled(ctx, id, receiver, enabled)
}

// Service implements the application contract without exposing credential resolution.
var _ Operations = (*Service)(nil)

// ReportExecution validates and persists an incoming execution report.
func (s *Service) ReportExecution(ctx context.Context, address, token string, report RunReport) error {
	if err := report.Validate(); err != nil {
		return err
	}
	if err := s.serviceOperations.ReportExecution(ctx, address, token, report); err != nil {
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
