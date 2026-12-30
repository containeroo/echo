package signal

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// HistoryPageSize limits the number of timeline entries returned at once.
	HistoryPageSize = 20
	// maxHistorySearchLength bounds a literal history search.
	maxHistorySearchLength = 256
	// maxHistoryCursorLength bounds encoded cursor input.
	maxHistoryCursorLength = 128
	// signalHistorySource orders signal events before notification rows on timestamp ties.
	signalHistorySource = 0
	// notificationHistorySource distinguishes delivery rows from signal events.
	notificationHistorySource = 1
)

// ErrRetryUnavailable indicates that a delivery is no longer eligible for manual retry.
var ErrRetryUnavailable = errors.New("notification cannot be retried")

// HistoryQuery selects authorized timeline entries before a stable cursor.
type HistoryQuery struct {
	// Window restricts activity to a selected time interval.
	Window *ActivityWindow
	// ReceiverID restricts notifications to a visible receiver.
	ReceiverID string
	// SignalID filters a specific signal, if supplied.
	SignalID string
	// Kind selects significant, all, ping, lifecycle, or notification events.
	Kind HistoryFilter
	// Search is a case-insensitive literal search of safe display metadata.
	Search string
	// Before is the exclusive ordering key from the previous page.
	Before HistoryCursor
}

// HistoryCursor identifies an exclusive timestamp, source and ID tuple.
type HistoryCursor struct {
	// At is the entry timestamp.
	At time.Time
	// Source separates signal events and delivery records.
	Source int
	// ID is the source-local identity.
	ID int64
}

// ParseHistoryCursor validates a bounded opaque cursor from a URL.
func ParseHistoryCursor(raw string) (HistoryCursor, error) {
	if raw == "" {
		return HistoryCursor{}, nil
	}
	if len(raw) > maxHistoryCursorLength {
		return HistoryCursor{}, ErrInvalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return HistoryCursor{}, ErrInvalid
	}
	return parseHistoryCursorKey(string(decoded))
}

// parseHistoryCursorKey validates the decoded timestamp, source and ID tuple.
func parseHistoryCursorKey(key string) (HistoryCursor, error) {
	parts := strings.Split(key, "|")
	if len(parts) != 3 {
		return HistoryCursor{}, ErrInvalid
	}
	at, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil || at.IsZero() {
		return HistoryCursor{}, ErrInvalid
	}
	source, err := strconv.Atoi(parts[1])
	if err != nil || !validHistorySource(source) {
		return HistoryCursor{}, ErrInvalid
	}
	id, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || id <= 0 {
		return HistoryCursor{}, ErrInvalid
	}
	return HistoryCursor{
		At:     at,
		Source: source,
		ID:     id,
	}, nil
}

// Encode returns the cursor suitable for a pagination link.
func (c HistoryCursor) Encode() string {
	// Include the source and ID to preserve ordering when multiple events share a timestamp.
	key := fmt.Sprintf("%s|%d|%d", c.At.UTC().Format(time.RFC3339Nano), c.Source, c.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(key))
}

// Validate checks accepted timeline filters without interpreting user text as SQL.
func (q HistoryQuery) Validate() error {
	if q.Window != nil && !q.Window.Valid() {
		return ErrInvalid
	}
	if !q.Kind.Valid() {
		return ErrInvalid
	}
	if len(q.Search) > maxHistorySearchLength || strings.ContainsRune(q.Search, 0) {
		return ErrInvalid
	}
	if q.ReceiverID != "" && q.Kind != HistoryNotifications {
		return ErrInvalid
	}
	if q.SignalID != "" {
		return validateID(q.SignalID)
	}
	return nil
}

// HistoryPage contains one bounded timeline page and an optional older-page cursor.
type HistoryPage struct {
	// Entries contains authorized timeline entries in reverse chronological order.
	Entries []HistoryEntry
	// Next identifies the next page, if present.
	Next string
}

// HistoryEntry is safe presentation metadata for a signal event or notification delivery.
type HistoryEntry struct {
	// Cursor identifies this entry in the timeline.
	HistoryCursor
	// SignalID identifies the current signal.
	SignalID string
	// SignalSlug is the current browser identifier.
	SignalSlug string `json:"-"`
	// GroupID identifies the current owning group.
	GroupID string
	// GroupName is the current group name.
	GroupName string
	// Title is the current signal name.
	Title string
	// Kind identifies a lifecycle event or notification.
	Kind EventKind
	// Reason explains the lifecycle event or safe delivery failure.
	Reason string
	// FailureMessage contains the diagnostic stored with a failed report or missing event.
	FailureMessage string
	// ExecutionSummary contains the summary stored with a successful completion event.
	ExecutionSummary string
	// OutageStart is the known start of a restored signal's outage.
	OutageStart *time.Time
	// Receiver is the captured receiver name, redacted across group moves.
	Receiver string
	// Trigger identifies the notification's originating lifecycle event.
	Trigger EventKind
	// Status describes the latest delivery state.
	Status DeliveryStatus
	// QueuedAt records when the delivery entered the observable queue.
	QueuedAt *time.Time
	// NextAttempt is the persisted retry deadline, if queued.
	NextAttempt *time.Time
	// AttemptCount counts all completed attempts, including previous retry budgets.
	AttemptCount int
	// Attempts contains the most recent completed attempts.
	Attempts []DeliveryAttempt
	// CanRetry authorizes showing the explicit retry action.
	CanRetry bool
}

// Label returns the event label used in history.
func (e HistoryEntry) Label() string {
	if e.Kind != EventNotification {
		return (Event{Kind: e.Kind}).Label()
	}
	switch e.Status {
	case DeliveryPending:
		return "Notification queued"
	case DeliveryRetrying:
		return "Notification failed · retrying"
	case DeliveryDelivered:
		return "Notification delivered"
	case DeliveryExhausted:
		return "Notification exhausted"
	case DeliveryCancelled:
		return "Notification cancelled"
	default:
		return "Notification"
	}
}

// TriggerLabel describes the signal event that queued a notification.
func (e HistoryEntry) TriggerLabel() string {
	return (Event{Kind: e.Trigger}).Label()
}

// OutageDuration formats a known recovery interval without inventing missing history.
func (e HistoryEntry) OutageDuration() string {
	if e.OutageStart == nil {
		return ""
	}
	return max(0, e.At.Sub(*e.OutageStart)).Round(time.Second).String()
}

// DeliveryAttempt describes one completed notification processing attempt.
type DeliveryAttempt struct {
	// Number is the lifetime attempt number.
	Number int `json:"number"`
	// At is the completion timestamp.
	At time.Time `json:"at"`
	// DurationMS is the elapsed processing time in milliseconds.
	DurationMS int64 `json:"duration_ms"`
	// Outcome is delivered, retrying, or exhausted.
	Outcome DeliveryStatus `json:"outcome"`
	// Error contains only bounded, credential-free diagnostics.
	Error string `json:"error"`
	// NextAttempt records the retry deadline selected after failure.
	NextAttempt *time.Time `json:"next_attempt"`
}

// Availability describes observed coverage rather than claiming unknown historical uptime.
type Availability struct {
	// Window is the reporting duration across all bars.
	Window time.Duration `json:"-"`
	// From is the start of the measured period, clipped to retained monitoring coverage.
	From *time.Time
	// Until is the snapshot time.
	Until time.Time
	// Percent is the percentage of covered time outside known outages.
	Percent float64
	// Incidents counts missing transitions during the measured period.
	Incidents int64
	// Days contains thirty equal rolling intervals, including unknown coverage.
	Days []AvailabilityDay
}

// Measured reports whether any positive monitoring coverage exists.
func (a Availability) Measured() bool { return a.From != nil && a.From.Before(a.Until) }

// AvailabilityDay describes coverage and availability for one availability interval.
type AvailabilityDay struct {
	// LongestSeconds measures the longest continuous outage inside this interval.
	LongestSeconds float64 `json:"longest_seconds"`
	// PausedSeconds measures explicitly suspended time in this interval.
	PausedSeconds float64 `json:"paused_seconds"`
	// DownSeconds measures observed outage time without percentage rounding.
	DownSeconds float64 `json:"down_seconds"`
	// From is the beginning of the interval.
	From time.Time `json:"from"`
	// Until is the end of the interval.
	Until time.Time `json:"until"`
	// MeasuredFrom is the first covered timestamp or nil when unknown.
	MeasuredFrom *time.Time `json:"measured_from"`
	// CoveredSeconds accounts for suspended intervals within a partially measured day.
	CoveredSeconds *float64 `json:"covered_seconds,omitempty"`
	// Percent is nil when no measurement exists.
	Percent *float64 `json:"percent"`
}

// Class selects a bounded visual state for the interval.
func (d AvailabilityDay) Class() string {
	if d.Percent == nil {
		return "unknown"
	}
	if *d.Percent < 100 {
		return "missing"
	}
	return "active"
}

// CoverageSeconds falls back to the measured span for uninterrupted snapshots.
func (d AvailabilityDay) CoverageSeconds() float64 {
	if d.CoveredSeconds != nil {
		return *d.CoveredSeconds
	}
	if d.MeasuredFrom == nil {
		return 0
	}
	return d.Until.Sub(*d.MeasuredFrom).Seconds()
}

// Description describes the interval and observed coverage for accessibility and tooltips.
func (d AvailabilityDay) Description() string {
	interval := fmt.Sprintf("%s – %s UTC", d.From.UTC().Format("Jan 2 15:04"), d.Until.UTC().Format("Jan 2 15:04"))
	if d.Percent == nil || d.MeasuredFrom == nil {
		return interval + ": No monitoring coverage"
	}
	covered := time.Duration(d.CoverageSeconds() * float64(time.Second))
	return fmt.Sprintf("%s: %.2f%% available · %.2f%% downtime over %s of measured coverage", interval, *d.Percent, 100-*d.Percent, covered.Round(time.Second))
}

// HistoryRepository exposes the browser operational timeline and explicit retries.
type HistoryRepository interface {
	// ActivityCounts counts retained reports in one authorized signal window.
	ActivityCounts(context.Context, string, ActivityWindow) (ActivityCounts, error)
	// History reads one authorized page.
	History(context.Context, HistoryQuery) (HistoryPage, error)
	// Availability reads coverage and downtime for one scoped signal.
	Availability(context.Context, string) (Availability, error)
	// RetryDelivery requeues an exhausted delivery without erasing attempts.
	RetryDelivery(context.Context, int64) error
}

// HTTPDeliveryError exposes only safe status metadata from an outgoing webhook.
type HTTPDeliveryError struct {
	// StatusCode is the rejected HTTP response code.
	StatusCode int
}

// Error returns a safe description without response text or credentials.
func (e *HTTPDeliveryError) Error() string {
	return fmt.Sprintf("webhook HTTP %d: delivery rejected or response unreadable", e.StatusCode)
}

// validHistorySource accepts the two persisted history cursor sources.
func validHistorySource(source int) bool {
	return source == signalHistorySource || source == notificationHistorySource
}
