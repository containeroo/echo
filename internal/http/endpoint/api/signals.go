package api

import (
	"net/http"
	"time"

	contract "github.com/containeroo/echo/internal/http/endpoint/contract"
	response "github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// signalInput defines a full signal replacement with human-readable durations.
type signalInput struct {
	// Title is the display name.
	Title string `json:"title"`
	// Description provides optional signal context.
	Description string `json:"description"`
	// Labels provides optional classification metadata.
	Labels signal.Labels `json:"labels"`
	// PingAlias is the optional readable ping endpoint.
	PingAlias string `json:"ping_alias"`
	// Every is a Go duration used for interval scheduling.
	Every string `json:"every"`
	// Cron is the optional cron schedule instead of an interval.
	Cron string `json:"cron"`
	// Timezone is the cron time zone.
	Timezone string `json:"timezone"`
	// GracePeriod is the allowed delay as a Go duration.
	GracePeriod string `json:"grace_period"`
	// MaxRuntime is the optional maximum execution duration.
	MaxRuntime string `json:"max_runtime"`
	// RuntimeWarning is the optional runtime warning threshold.
	RuntimeWarning string `json:"runtime_warning,omitempty"`
	// Metrics defines the allowed report keys and their conditions.
	Metrics []signal.Metric `json:"metrics,omitempty"`
	// DegradationPercent enables detection when positive.
	DegradationPercent int `json:"degradation_percent,omitempty"`
	// DegradationMinimum is the absolute runtime increase as a Go duration.
	DegradationMinimum string `json:"degradation_minimum,omitempty"`
	// DegradationConsecutive controls the required anomaly streak.
	DegradationConsecutive int `json:"degradation_consecutive,omitempty"`
	// HeartbeatTimeout is the optional liveness timeout.
	HeartbeatTimeout string `json:"heartbeat_timeout,omitempty"`
	// ProgressTimeout is the optional explicit progress timeout.
	ProgressTimeout string `json:"progress_timeout,omitempty"`
	// FailureMessages enables retention of diagnostics submitted with failed reports.
	FailureMessages bool `json:"failure_messages"`
	// SuccessSummaries controls retention of successful execution summaries.
	SuccessSummaries bool `json:"success_summaries,omitempty"`
	// StartImmediately arms a signal without waiting for its first ping.
	StartImmediately bool `json:"start_immediately"`
	// Secure requires ping authentication.
	Secure bool `json:"secure"`
	// PingToken replaces the ping credential; omission preserves it when secured.
	PingToken string `json:"ping_token"`
	// Receivers lists the assigned receiver identifiers.
	Receivers []string `json:"receiver_ids"`
	// DisabledReceivers lists assigned destinations muted for this signal.
	DisabledReceivers []string `json:"disabled_receiver_ids"`
}

// record converts public input to the existing validated signal model.
func (i signalInput) record(id string) (signal.Record, error) {
	schedule, err := i.schedule()
	if err != nil {
		return signal.Record{}, err
	}

	limits, err := contract.ExecutionLimits(i.MaxRuntime, i.RuntimeWarning, i.HeartbeatTimeout, i.ProgressTimeout)
	if err != nil {
		return signal.Record{}, err
	}

	degradation, err := contract.DegradationPolicy(i.DegradationPercent, i.DegradationMinimum, i.DegradationConsecutive)
	if err != nil {
		return signal.Record{}, err
	}

	digest, err := i.pingDigest()
	if err != nil {
		return signal.Record{}, err
	}

	return signal.Record{
		ID:                id,
		Title:             i.Title,
		Description:       i.Description,
		Labels:            i.Labels,
		PingAlias:         i.PingAlias,
		Schedule:          schedule,
		MaxRuntime:        limits.MaxRuntime,
		RuntimeWarning:    limits.RuntimeWarning,
		Metrics:           i.Metrics,
		Degradation:       degradation,
		HeartbeatTimeout:  limits.HeartbeatTimeout,
		ProgressTimeout:   limits.ProgressTimeout,
		FailureMessages:   i.FailureMessages,
		SuccessSummaries:  i.SuccessSummaries,
		StartImmediately:  i.StartImmediately,
		Secure:            i.Secure,
		PingTokenHash:     digest,
		Receivers:         i.Receivers,
		DisabledReceivers: i.DisabledReceivers,
	}, nil
}

// schedule parses the selected schedule and optional grace period.
func (i signalInput) schedule() (signal.Schedule, error) {
	schedule, err := i.baseSchedule()
	if err != nil {
		return signal.Schedule{}, err
	}

	if i.GracePeriod == "" {
		return schedule, nil
	}

	schedule.GracePeriod, err = time.ParseDuration(i.GracePeriod)
	if err != nil {
		return signal.Schedule{}, signal.ErrInvalid
	}

	return schedule, nil
}

// baseSchedule parses a cron or interval schedule without mixing the two.
func (i signalInput) baseSchedule() (signal.Schedule, error) {
	if i.Cron != "" && i.Every != "" {
		return signal.Schedule{}, signal.ErrInvalid
	}

	if i.Cron != "" {
		return signal.Schedule{Cron: i.Cron, Timezone: i.Timezone}, nil
	}

	every, err := time.ParseDuration(i.Every)
	if err != nil {
		return signal.Schedule{}, signal.ErrInvalid
	}

	return signal.Schedule{ExpectedEvery: every}, nil
}

// pingDigest validates and hashes an explicitly supplied ping credential.
func (i signalInput) pingDigest() ([]byte, error) {
	if i.PingToken == "" {
		return nil, nil
	}

	if !i.Secure || !security.ValidSecret(i.PingToken) {
		return nil, signal.ErrInvalid
	}

	return security.Digest(i.PingToken), nil
}

// signalResponse contains public signal metadata without authentication material.
type signalResponse struct {
	// Managed indicates that deployment YAML controls the resource.
	Managed bool `json:"managed,omitempty"`
	// ID identifies the signal.
	ID string `json:"id"`
	// GroupID identifies the owning group.
	GroupID string `json:"group_id"`
	// Title is the display name.
	Title string `json:"title"`
	// Description provides optional context.
	Description string `json:"description"`
	// Labels contains classification metadata.
	Labels signal.Labels `json:"labels"`
	// PingAlias is the optional readable ping identifier.
	PingAlias string `json:"ping_alias"`
	// PingPath is the preferred ping endpoint.
	PingPath string `json:"ping_path"`
	// PermanentPingPath is the immutable ping endpoint.
	PermanentPingPath string `json:"permanent_ping_path"`
	// Every is the interval as a Go duration.
	Every string `json:"every"`
	// Cron is the optional cron expression.
	Cron string `json:"cron"`
	// Timezone is the cron time zone.
	Timezone string `json:"timezone"`
	// GracePeriod is the allowed delay as a Go duration.
	GracePeriod string `json:"grace_period"`
	// MaxRuntime is the configured maximum execution duration.
	MaxRuntime string `json:"max_runtime"`
	// RuntimeWarning is the optional runtime warning threshold.
	RuntimeWarning string `json:"runtime_warning,omitempty"`
	// Metrics defines the allowed report keys and their conditions.
	Metrics []signal.Metric `json:"metrics,omitempty"`
	// DegradationPercent enables detection when positive.
	DegradationPercent int `json:"degradation_percent,omitempty"`
	// DegradationMinimum is the absolute runtime increase as a Go duration.
	DegradationMinimum string `json:"degradation_minimum,omitempty"`
	// DegradationConsecutive controls the required anomaly streak.
	DegradationConsecutive int `json:"degradation_consecutive,omitempty"`
	// HeartbeatTimeout is the optional liveness timeout.
	HeartbeatTimeout string `json:"heartbeat_timeout,omitempty"`
	// ProgressTimeout is the optional explicit progress timeout.
	ProgressTimeout string `json:"progress_timeout,omitempty"`
	// RuntimeDegraded indicates an active completed-runtime warning.
	RuntimeDegraded bool `json:"runtime_degraded,omitempty"`
	// SlowCount counts running executions past their warning threshold.
	SlowCount int64 `json:"slow_count,omitempty"`
	// FailureMessages reports whether failure diagnostics are retained.
	FailureMessages bool `json:"failure_messages"`
	// SuccessSummaries controls retention of successful execution summaries.
	SuccessSummaries bool `json:"success_summaries,omitempty"`
	// LastPing records the last successful ping.
	LastPing *time.Time `json:"last_ping"`
	// Status describes current signal health.
	Status signal.Status `json:"status"`
	// PauseMode indicates why monitoring is suspended, if applicable.
	PauseMode signal.PauseMode `json:"pause_mode,omitempty"`
	// PauseUntil is the deadline for a timed pause.
	PauseUntil *time.Time `json:"pause_until,omitempty"`
	// Secure indicates whether ping authentication is required.
	Secure bool `json:"secure"`
	// ReceiverIDs lists assigned receiver identifiers.
	ReceiverIDs []string `json:"receiver_ids"`
	// DisabledReceiverIDs lists assigned destinations muted for this signal.
	DisabledReceiverIDs []string `json:"disabled_receiver_ids"`
}

// signalView projects a signal without authentication material.
func signalView(r signal.Record) signalResponse {
	every := r.ExpectedEvery.String()
	if r.Cron != "" {
		every = ""
	}

	labels := r.Labels
	if labels == nil {
		labels = signal.Labels{}
	}

	return signalResponse{
		Managed:                r.Managed,
		ID:                     r.ID,
		GroupID:                r.GroupID,
		Title:                  r.Title,
		Description:            r.Description,
		Labels:                 labels,
		PingAlias:              r.PingAlias,
		PingPath:               r.PingPath(),
		PermanentPingPath:      "/ping/" + r.ID,
		Every:                  every,
		Cron:                   r.Cron,
		Timezone:               r.Timezone,
		GracePeriod:            r.GracePeriod.String(),
		MaxRuntime:             r.MaxRuntime.String(),
		RuntimeWarning:         contract.OptionalDuration(r.RuntimeWarning),
		Metrics:                r.Metrics,
		DegradationPercent:     r.Degradation.Percent,
		DegradationMinimum:     contract.OptionalDuration(r.Degradation.Minimum),
		DegradationConsecutive: r.Degradation.Consecutive,
		RuntimeDegraded:        r.RuntimeDegraded,
		HeartbeatTimeout:       contract.OptionalDuration(r.HeartbeatTimeout),
		ProgressTimeout:        contract.OptionalDuration(r.ProgressTimeout),
		SlowCount:              r.SlowCount,
		FailureMessages:        r.FailureMessages,
		SuccessSummaries:       r.SuccessSummaries,
		LastPing:               r.LastPing,
		Status:                 r.Status,
		PauseMode:              r.PauseMode,
		PauseUntil:             r.PauseUntil,
		Secure:                 r.Secure,
		ReceiverIDs:            r.Receivers,
		DisabledReceiverIDs:    append([]string{}, r.DisabledReceivers...),
	}
}

// ListSignals lists health and schedule metadata within the current group.
func (a API) ListSignals(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Signals.Signals(r.Context())
	if a.apiError(w, r, err) {
		return
	}

	out := make([]signalResponse, 0, len(rows))
	for _, s := range rows {
		out = append(out, signalView(s))
	}

	response.JSON(w, http.StatusOK, out)
}

// GetSignal returns one signal within the authorized scope.
func (a API) GetSignal(w http.ResponseWriter, r *http.Request) {
	record, err := a.Signals.Signal(r.Context(), r.PathValue("id"))
	if a.apiError(w, r, err) {
		return
	}

	response.JSON(w, http.StatusOK, signalView(record))
}

// savedSignalResponse returns the identifier and both ping paths after saving.
type savedSignalResponse struct {
	// ID identifies the saved signal.
	ID string `json:"id"`
	// PingPath is the preferred ping endpoint.
	PingPath string `json:"ping_path"`
	// PermanentPingPath is the immutable ping endpoint.
	PermanentPingPath string `json:"permanent_ping_path"`
}

// SaveSignal creates or fully replaces a signal using the existing service validation.
func (a API) SaveSignal(w http.ResponseWriter, r *http.Request) {
	var input signalInput
	if !response.DecodeJSON(w, r, &input, response.MaxJSONBodySize) {
		return
	}

	record, err := input.record(r.PathValue("id"))
	if a.apiError(w, r, err) {
		return
	}

	id, err := a.Signals.SaveSignal(r.Context(), record)
	if a.apiError(w, r, err) {
		return
	}
	a.audit(r, id)

	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}

	record.ID = id
	response.JSON(w, status, savedSignalResponse{
		ID:                id,
		PingPath:          record.PingPath(),
		PermanentPingPath: "/ping/" + id,
	})
}

// receiverEnabledInput requires an explicit desired assignment state.
type receiverEnabledInput struct {
	// Enabled controls admission of future notifications to this receiver.
	Enabled *bool `json:"enabled"`
}

// SetSignalReceiverEnabled updates one assignment without replacing signal configuration.
func (a API) SetSignalReceiverEnabled(w http.ResponseWriter, r *http.Request) {
	var input receiverEnabledInput
	if !response.DecodeJSON(w, r, &input, response.MaxJSONBodySize) {
		return
	}

	if input.Enabled == nil {
		a.apiError(w, r, signal.ErrInvalid)
		return
	}

	id := r.PathValue("id")
	if a.apiError(w, r, a.Signals.SetSignalReceiverEnabled(r.Context(), id, r.PathValue("receiver"), *input.Enabled)) {
		return
	}
	a.audit(r, id)

	w.WriteHeader(http.StatusNoContent)
}

// DeleteSignal removes only a signal within the verified group.
func (a API) DeleteSignal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.apiError(w, r, a.Signals.DeleteSignal(r.Context(), id)) {
		return
	}
	a.audit(r, id)

	w.WriteHeader(http.StatusNoContent)
}

// eventResponse contains public event history metadata.
type eventResponse struct {
	// SignalID identifies the signal.
	SignalID string `json:"signal_id"`
	// Kind identifies the event type.
	Kind signal.EventKind `json:"kind"`
	// At records the event time.
	At time.Time `json:"at"`
	// Title is the signal display name.
	Title string `json:"title"`
}

// eventView projects one event without internal delivery metadata.
func eventView(e signal.Event) eventResponse {
	return eventResponse{
		SignalID: e.SignalID,
		Kind:     e.Kind,
		At:       e.At,
		Title:    e.Title,
	}
}

// History lists the most recent 100 events in the current group.
func (a API) History(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Signals.Events(r.Context())
	if a.apiError(w, r, err) {
		return
	}

	out := make([]eventResponse, 0, len(rows))
	for _, e := range rows {
		out = append(out, eventView(e))
	}

	response.JSON(w, http.StatusOK, out)
}

// SignalHistory returns up to 100 events for an existing scoped signal.
func (a API) SignalHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	if _, err := a.Signals.Signal(r.Context(), id); a.apiError(w, r, err) {
		return
	}

	rows, err := a.Signals.EventsForSignal(r.Context(), id)
	if a.apiError(w, r, err) {
		return
	}

	out := make([]eventResponse, 0, len(rows))
	for _, e := range rows {
		out = append(out, eventView(e))
	}

	response.JSON(w, http.StatusOK, out)
}
