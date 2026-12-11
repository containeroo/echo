package signal

import (
	"context"
	"time"
)

// PauseMode determines when suspended monitoring resumes.
type PauseMode string

const (
	// PauseManual suspends monitoring until an authorized user resumes it.
	PauseManual PauseMode = "manual"
	// PauseUntilPing resumes monitoring on the next new authenticated report.
	PauseUntilPing PauseMode = "ping"
	// PauseTimed resumes monitoring at a persisted deadline.
	PauseTimed PauseMode = "timed"
	// MaxPauseDuration bounds a timed pause to one year.
	MaxPauseDuration = 365 * 24 * time.Hour
)

// PauseRequest selects the suspension mode and duration, if timed.
type PauseRequest struct {
	// Mode selects manual, next-ping or timed resumption.
	Mode PauseMode
	// Duration is positive only for a timed pause.
	Duration time.Duration
}

// Validate rejects unknown modes and durations that do not belong to the selected mode.
func (p PauseRequest) Validate() error {
	switch p.Mode {
	case PauseTimed:
		if p.Duration < time.Second || p.Duration > MaxPauseDuration {
			return ErrInvalid
		}
	case PauseManual, PauseUntilPing:
		if p.Duration != 0 {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

// PauseControls manages monitoring suspension without changing a signal's configuration.
type PauseControls interface {
	// PauseSignal suspends an authorized signal.
	PauseSignal(context.Context, string, PauseRequest) error
	// ResumeSignal resumes an authorized signal.
	ResumeSignal(context.Context, string) error
}

// PauseSignal validates a pause request before applying it transactionally.
func (s *Service) PauseSignal(ctx context.Context, id string, request PauseRequest) error {
	if err := validateID(id); err != nil {
		return err
	}
	if err := request.Validate(); err != nil {
		return err
	}
	return s.serviceOperations.PauseSignal(ctx, id, request)
}

// ResumeSignal validates the signal identifier before restarting monitoring.
func (s *Service) ResumeSignal(ctx context.Context, id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	return s.serviceOperations.ResumeSignal(ctx, id)
}
