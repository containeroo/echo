package signal

import (
	"context"

	"github.com/containeroo/echo/pkg/protocol"
)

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
func (s *Service) ReportExecution(ctx context.Context, address, token string, report protocol.RunReport) error {
	if err := report.Validate(); err != nil {
		return err
	}

	if err := s.serviceOperations.ReportExecution(ctx, address, token, report); err != nil {
		return err
	}

	switch report.Action {
	case protocol.RunStart:
		s.metrics.RecordReport(ReportStart)
	case protocol.RunHeartbeat:
		s.metrics.RecordReport(ReportHeartbeat)
	case protocol.RunProgress:
		s.metrics.RecordReport(ReportProgress)
	case protocol.RunSuccess:
		s.metrics.RecordReport(ReportPing)
	case protocol.RunFailure:
		s.metrics.RecordReport(ReportFailure)
	}

	return nil
}

// AssignSignalReceiver validates both identifiers before attaching a destination.
func (s *Service) AssignSignalReceiver(ctx context.Context, id, receiver string) error {
	if err := validateID(id); err != nil {
		return err
	}

	if err := validateID(receiver); err != nil {
		return err
	}

	return s.serviceOperations.AssignSignalReceiver(ctx, id, receiver)
}
