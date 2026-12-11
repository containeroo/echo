// Package notification adapts stored receiver settings to Notifykit targets.
package notification

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/containeroo/notifykit/notify"
	"github.com/containeroo/notifykit/targets/email"
	"github.com/containeroo/notifykit/targets/webhook"
	"github.com/containeroo/notifykit/templates"
	"github.com/containeroo/tmplfuncs"

	"github.com/containeroo/echo/internal/ascii"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	presets "github.com/containeroo/echo/templates"
)

const (
	// userAgentHeader identifies the application sending an HTTP request.
	userAgentHeader = "User-Agent"
	// idempotencyHeader identifies a delivery across attempts.
	idempotencyHeader = "Idempotency-Key"
	// testHeader distinguishes test notifications from actual signal events.
	testHeader = "X-Echo-Test"
	// deliveryTimeout bounds a notification transport attempt.
	deliveryTimeout = 10 * time.Second
	// sampleExpectedInterval sets the sample signal cadence.
	sampleExpectedInterval = 24 * time.Hour
	// sampleGracePeriod sets the sample signal's grace period.
	sampleGracePeriod = 15 * time.Minute
	// sampleDowntime simulates an outage before a restored sample event.
	sampleDowntime = 4 * time.Minute
	// maxTestErrorCodeLength bounds opt-in remote error codes returned to receiver editors.
	maxTestErrorCodeLength = 80
	// maxPreviewBodyBytes bounds rendered preview bodies.
	maxPreviewBodyBytes = 256 * 1024
	// maxPreviewTitleBytes bounds rendered preview titles.
	maxPreviewTitleBytes = 4096
)

// message adapts a signal or synthetic test event to Notifykit's notification contract.
type message signal.Event

// messageData exposes signal state and custom values to receiver templates.
type messageData struct {
	// message provides the underlying event fields for template evaluation.
	message
	// SignalTitle is the original signal title, independent of notification rendering.
	SignalTitle string `json:"-"`
	// Title is the rendered notification title (the original title during title rendering).
	Title string `json:"-"`
	// Kind preserves the string-valued event kind exposed to custom templates.
	Kind string `json:"-"`
	// Status identifies the lifecycle event represented by this message.
	Status string `json:"-"`
	// EventLabel is the human-readable name of the event.
	EventLabel string `json:"-"`
	// Timestamp records when the event occurred.
	Timestamp time.Time `json:"-"`
	// Vars holds additional receiver-specific template variables.
	Vars map[string]string `json:"-"`
	// Payload contains an optional receiver-specific payload.
	Payload any `json:"-"`
}

// ID identifies the signal associated with a notification message.
func (m message) ID() string { return m.SignalID }

// Data supplies signal metadata and custom variables to notification templates.
func (m message) Data(_ string, vars map[string]any, subject string) any {
	values := make(map[string]string, len(vars))
	for name, value := range vars {
		if text, ok := value.(string); ok {
			values[name] = text
		}
	}
	return messageData{
		SignalTitle: cmp.Or(m.Title, m.SignalID),
		message:     m,
		Title:       cmp.Or(subject, m.Title, m.SignalID),
		Kind:        string(m.Kind),
		Status:      string(m.Kind),
		EventLabel:  signal.Event(m).Label(),
		Timestamp:   m.At,
		Vars:        values,
	}
}

// deliveryTarget validates and dispatches a Notifykit notification payload.
type deliveryTarget interface {
	notify.Target
	Validate(notify.Payload) error
}

// notificationFuncs includes the formatDuration alias used by existing presets.
var notificationFuncs = func() templates.Option {
	funcs := tmplfuncs.FuncMap()
	funcs["formatDuration"] = tmplfuncs.DurationValue

	return templates.WithFuncs(funcs)
}()

// target validates and configures a Notifykit webhook or email target.
func target(r signal.Receiver, userAgent string) (deliveryTarget, error) {
	s := r.Settings
	subject, err := titleTemplate(s.Title)
	if err != nil {
		return nil, signal.InvalidField("title", err.Error())
	}

	switch r.Kind {
	case signal.ReceiverWebhook:
		method, err := webhookMethod(s.Method)
		if err != nil {
			return nil, err
		}

		body, err := bodyTemplate(r.Kind, s.Body)
		if err != nil {
			return nil, signal.InvalidField("body", err.Error())
		}

		rule := s.Response.Rule()
		if err := rule.Validate(); err != nil {
			return nil, signal.InvalidField("response_mode", err.Error())
		}
		return webhook.New(
			webhook.WithURL(s.URL),
			webhook.WithMethod(method),
			webhook.WithTitleTemplate(subject),
			webhook.WithHeaders(s.Headers),
			webhook.WithUserAgent(userAgent),
			webhook.WithTemplate(body),
			webhook.WithClient(signedWebhookClient(s.SigningKey)),
			webhook.WithResponseRule(rule),
			webhook.WithDiscardResponseBody(),
		), nil
	case signal.ReceiverEmail:
		if s.Response.Configured() {
			return nil, signal.InvalidField("response_mode", "Response validation is only available for webhooks.")
		}
		body, err := bodyTemplate(r.Kind, s.Body)
		if err != nil {
			return nil, signal.InvalidField("body", err.Error())
		}

		return email.New(
			email.WithHost(s.Host),
			email.WithPort(s.Port),
			email.WithFrom(s.From),
			email.WithTo(s.To...),
			email.WithCredentials(s.User, s.Password),
			email.WithTLSMode(email.TLSMode(s.TLS)),
			email.WithTimeout(deliveryTimeout),
			email.WithMailer(userAgent),
			email.WithTemplate(body),
			email.WithSubjectTemplate(subject),
		), nil
	}

	return nil, errors.New("unknown receiver type")
}

// webhookMethod resolves the default and rejects unsupported webhook HTTP methods.
func webhookMethod(method string) (string, error) {
	method = cmp.Or(method, http.MethodPost)
	switch method {
	case http.MethodPost, http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return method, nil
	default:
		return "", signal.InvalidField("method", "Select a supported HTTP method.")
	}
}

// Validate checks whether a receiver can render and deliver its sample payload.
func Validate(r signal.Receiver) error {
	if r.Kind == signal.ReceiverWebhook {
		for name := range r.Settings.Headers {
			if reservedWebhookHeader(name) {
				return signal.InvalidField("header_name", fmt.Sprintf("Header %q is managed by Echo.", http.CanonicalHeaderKey(name)))
			}
		}
	}

	t, err := target(r, NewSender("").userAgent)
	if err != nil {
		return err
	}

	for _, kind := range []signal.EventKind{signal.EventMissing, signal.EventRestored} {
		for _, test := range []bool{false, true} {
			if err := t.Validate(payload(r, sampleEvent(kind, test))); err != nil {
				return err
			}
		}
	}
	return nil
}

// Sender delivers notifications using the running application's build identity.
type Sender struct {
	// logger records credential-free manual delivery diagnostics.
	logger *slog.Logger
	// userAgent identifies Echo and its build version in outgoing webhook and email messages.
	userAgent string
	// publicURL includes the configured route prefix for browser-visible signal links.
	publicURL string
}

// NewSender creates a notification sender for the supplied application version.
func NewSender(version string) *Sender {
	return &Sender{
		logger:    slog.Default(),
		userAgent: "echo/" + cmp.Or(strings.TrimSpace(version), "dev"),
	}
}

// SetLogger configures the application logger before delivery starts.
func (s *Sender) SetLogger(logger *slog.Logger) {
	s.logger = logger
}

// SetPublicURL configures the signal overview base URL before delivery starts.
func (s *Sender) SetPublicURL(publicURL, prefix string) {
	s.publicURL = strings.TrimRight(publicURL, "/")
	if prefix != "" && !strings.HasSuffix(s.publicURL, prefix) {
		s.publicURL += prefix
	}
}

// signalURL returns the browser overview address for an actual event.
func (s *Sender) signalURL(e signal.Event) string {
	if e.Test || s.publicURL == "" {
		return ""
	}
	if e.GroupID == "" || e.SignalID == "" {
		return ""
	}
	address, err := url.Parse(s.publicURL)
	if err != nil || !validSignalURL(address) {
		return ""
	}

	return s.publicURL + "/groups/" + url.PathEscape(e.GroupID) + "/signals/" + url.PathEscape(e.SignalID)
}

// validSignalURL accepts absolute browser URLs without credentials, queries or fragments.
func validSignalURL(address *url.URL) bool {
	if address.Host == "" || address.User != nil {
		return false
	}
	if address.RawQuery != "" || address.ForceQuery {
		return false
	}
	if address.Fragment != "" {
		return false
	}
	return address.Scheme == "http" || address.Scheme == "https"
}

// Send dispatches an event with a stable webhook idempotency key.
func (s *Sender) Send(ctx context.Context, r signal.Receiver, e signal.Event) error {
	e.SignalURL = s.signalURL(e)
	_, err := s.send(ctx, r, e)
	return err
}

// send dispatches one notification and retains the safe response status for tests.
func (s *Sender) send(ctx context.Context, r signal.Receiver, e signal.Event) (notify.DeliveryResult, error) {
	if !r.ValidSigningKey() {
		return notify.DeliveryResult{}, errors.New("webhook signing key is invalid")
	}

	saved := r.Settings
	if r.Kind == signal.ReceiverWebhook {
		r.Settings.Headers = webhookHeaders(saved.Headers, e)
	}

	t, err := target(r, s.userAgent)
	if err != nil {
		return notify.DeliveryResult{}, err
	}

	result, err := t.Send(ctx, payload(r, e))
	if err == nil {
		return result, nil
	}
	if e.Test {
		return result, testDeliveryError(saved, result.StatusCode, err)
	}
	// A response matcher can extract arbitrary remote text, including echoed credentials.
	// Keep only safe HTTP metadata in errors that may reach the worker log.
	if signal.ValidHTTPStatusCode(result.StatusCode) {
		return result, &signal.HTTPDeliveryError{StatusCode: result.StatusCode}
	}
	return result, errors.New("receiver delivery failed")
}

// reservedWebhookHeader reports whether a header is controlled by Echo.
func reservedWebhookHeader(name string) bool {
	switch http.CanonicalHeaderKey(name) {
	case userAgentHeader, idempotencyHeader, testHeader, security.TimestampHeader, security.SignatureHeader:
		return true
	default:
		return false
	}
}

// webhookHeaders copies custom headers and adds authoritative delivery metadata.
func webhookHeaders(saved map[string]string, e signal.Event) map[string]string {
	headers := make(map[string]string, len(saved)+2)
	for name, value := range saved {
		if !reservedWebhookHeader(name) {
			headers[name] = value
		}
	}
	if e.DeliveryID != "" {
		headers[idempotencyHeader] = e.DeliveryID
	}
	if e.Test {
		headers[testHeader] = "true"
	}
	return headers
}

// testDeliveryError retains only the validator's rejection reason and an opt-in safe error code.
func testDeliveryError(settings signal.ReceiverSettings, status int, err error) *signal.TestDeliveryError {
	failure := &signal.TestDeliveryError{StatusCode: status}
	if !signal.ValidHTTPStatusCode(status) {
		return failure
	}
	// NotifyKit exposes validation failures as errors, not a structured result.
	// Match only its exact evaluation-error format; never forward arbitrary transport errors.
	for _, reason := range []string{"response did not match the acceptance rule", "unexpected HTTP status"} {
		prefix := fmt.Sprintf("webhook HTTP %d: %s", status, reason)
		if err.Error() != prefix && !strings.HasPrefix(err.Error(), prefix+": ") {
			continue
		}
		failure.ResponseRejected = true
		failure.ErrorCode = responseErrorCode(settings, err.Error(), prefix)
		return failure
	}
	return failure
}

// responseErrorCode extracts an opt-in safe diagnostic from a response validation error.
func responseErrorCode(settings signal.ReceiverSettings, message, prefix string) string {
	if settings.Response.JSON == nil || settings.Response.JSON.ErrorPointer == "" {
		return ""
	}

	code, found := strings.CutPrefix(message, prefix+": ")
	if !found || !safeTestErrorCode(settings, code) {
		return ""
	}

	return code
}

// safeTestErrorCode allows bounded identifier-like diagnostics, excluding known receiver values.
func safeTestErrorCode(settings signal.ReceiverSettings, code string) bool {
	if code == "" || len(code) > maxTestErrorCodeLength {
		return false
	}

	for i, c := range code {
		if !validDiagnosticCharacter(i, c) {
			return false
		}
	}

	// Avoid reflecting credentials even if the remote service deliberately echoes them.
	values := []string{settings.URL, settings.SigningKey, settings.User, settings.Password}
	if decoded, err := url.QueryUnescape(settings.URL); err == nil {
		values = append(values, decoded)
	}

	for _, value := range settings.Headers {
		values = append(values, value)
	}

	for _, value := range settings.Vars {
		values = append(values, value)
	}

	for _, value := range values {
		if strings.Contains(strings.ToLower(value), strings.ToLower(code)) {
			return false
		}
	}
	return true
}

// signedWebhookClient preserves Notifykit's transport and refuses redirects to other destinations.
func signedWebhookClient(key string) *http.Client {
	client := webhook.NewClient(deliveryTimeout)
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}

	if key != "" {
		client.Transport = signingTransport{next: transport, key: key}
	}

	// Do not forward receiver credentials or signatures to a redirect destination.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return client
}

// SendTest sends a simulated lifecycle event using the saved receiver configuration.
func (s *Sender) SendTest(ctx context.Context, r signal.Receiver, kind signal.EventKind) error {
	if !kind.Notifies() {
		return signal.InvalidField("event", "Choose Missing or Signal restored.")
	}

	started := time.Now()
	logger := s.logger.With("receiver_id", r.ID, "receiver_name", r.Name, "kind", r.Kind, "notification_event", kind)
	logger.DebugContext(ctx, "testing receiver", "event", "receiver_test_started")

	id, err := security.Generate()
	if err != nil {
		logger.ErrorContext(ctx, "prepare receiver test", "event", "receiver_test_failed", "reason", "test_id_generation_failed")
		return err
	}

	event := testNotification(r, id, started.UTC(), kind)
	result, err := s.send(ctx, r, event)
	if err == nil {
		attrs := testResultAttrs(result.StatusCode, time.Since(started))
		logger.LogAttrs(ctx, slog.LevelDebug, "receiver test succeeded", append(attrs, slog.String("event", "receiver_test_succeeded"))...)
		return nil
	}

	failure, ok := errors.AsType[*signal.TestDeliveryError](err)
	if !ok {
		failure = &signal.TestDeliveryError{StatusCode: result.StatusCode}
	}
	logTestFailure(ctx, logger, failure, time.Since(started))
	return failure
}

// testResultAttrs includes only elapsed time and a valid HTTP response status when available.
func testResultAttrs(status int, duration time.Duration) []slog.Attr {
	attrs := []slog.Attr{slog.Duration("duration", duration)}
	if signal.ValidHTTPStatusCode(status) {
		attrs = append(attrs, slog.Int("status_code", status))
	}
	return attrs
}

// logTestFailure records only the same sanitized diagnostics exposed to authorized receiver editors.
func logTestFailure(ctx context.Context, logger *slog.Logger, failure *signal.TestDeliveryError, duration time.Duration) {
	attrs := append(testResultAttrs(failure.StatusCode, duration), slog.String("event", "receiver_test_failed"))
	reason := "delivery_failed"
	if failure.ResponseRejected {
		reason = "response_validation_failed"
	}
	attrs = append(attrs, slog.String("reason", reason))
	if failure.ErrorCode != "" {
		attrs = append(attrs, slog.String("error_code", failure.ErrorCode))
	}
	logger.LogAttrs(ctx, slog.LevelWarn, "receiver test failed", attrs...)
}

// testNotification prepares a transient event without changing the receiver configuration.
func testNotification(r signal.Receiver, id string, at time.Time, kind signal.EventKind) signal.Event {
	event := sampleEventAt(kind, true, at)
	event.Title = cmp.Or(r.Name, "Example signal")
	event.SignalURL = ""
	event.DeliveryID = "test-" + id
	return event
}

// sampleEvent supplies representative, non-secret data for validation and previews.
func sampleEvent(kind signal.EventKind, test bool) signal.Event {
	event := sampleEventAt(kind, test, time.Now().UTC())
	if kind == signal.EventMissing {
		event.FailureMessage = "Example diagnostic: destination filesystem is full"
	}
	if kind == signal.EventRestored {
		event.ExecutionSummary = "Example summary: backup completed and checksums verified"
	}
	return event
}

// sampleEventAt builds coherent example timestamps relative to the supplied event time.
func sampleEventAt(kind signal.EventKind, test bool, at time.Time) signal.Event {
	nextExpected := at.Add(-sampleGracePeriod)
	lastPing := nextExpected.Add(-sampleExpectedInterval)
	event := signal.Event{
		SignalID:     "example-signal",
		GroupID:      "example-group",
		SignalURL:    "https://echo.example.com/groups/example-group/signals/example-signal",
		Title:        "Nightly backup",
		Description:  "Daily database backup to object storage.",
		Labels:       signal.Labels{"environment": "production", "service": "postgresql"},
		GroupName:    "Infrastructure",
		Kind:         kind,
		Test:         test,
		At:           at,
		Reason:       "Ping deadline exceeded",
		Since:        at.Sub(lastPing),
		LateAfter:    sampleExpectedInterval,
		GracePeriod:  sampleGracePeriod,
		LastPing:     &lastPing,
		NextExpected: &nextExpected,
	}

	if kind == signal.EventRuntimeWarning {
		event.Reason = "Runtime warning threshold exceeded"
	}
	if kind == signal.EventRestored {
		outageStart := at.Add(-sampleDowntime)
		lastPing = at
		nextExpected = at.Add(sampleExpectedInterval)
		event.Reason = "Successful ping"
		event.Since = 0
		event.OutageStart = &outageStart
		event.Downtime = sampleDowntime
	}

	return event
}

// payload supplies the immutable receiver variables to Notifykit.
func payload(r signal.Receiver, e signal.Event) notify.Payload {
	vars := make(map[string]any, len(r.Settings.Vars))
	for name, value := range r.Settings.Vars {
		vars[name] = value
	}

	return notify.Payload{
		Notification: message(e),
		Receiver:     r.ID,
		CustomData:   vars,
	}
}

// titleTemplate renders the configured title before the body and guarantees a test prefix.
func titleTemplate(source string) (*templates.StringTemplate, error) {
	raw, err := templates.ParseStringTemplate("title", cmp.Or(source, presets.Title), notificationFuncs, templates.WithMissingKey(templates.MissingKeyZero))
	if err != nil {
		return nil, err
	}
	return templates.ParseStringTemplate("title-wrapper", "{{ renderTitle . }}", templates.WithFunc("renderTitle", func(data messageData) (string, error) {
		title, err := raw.Render(data)
		if err != nil {
			return "", err
		}

		title = strings.TrimSpace(title)
		if title == "" {
			return "", errors.New("notification title must not be empty")
		}

		if data.Test && !hasTestTitlePrefix(title) {
			title = "[TEST] " + title
		}

		return title, nil
	}))
}

// Preview renders the same title and body as delivery without resolving secrets or sending traffic.
func Preview(kind signal.ReceiverKind, settings signal.ReceiverSettings, event signal.EventKind, test bool) (renderedTitle, renderedBody string, err error) {
	if !event.Notifies() {
		return "", "", signal.InvalidField("event", "Choose Missing or Signal restored.")
	}

	title, err := titleTemplate(settings.Title)
	if err != nil {
		return "", "", signal.InvalidField("title", err.Error())
	}

	sample, err := signal.SampleReceiverSecrets(signal.Receiver{
		Settings: signal.ReceiverSettings{
			Vars:           settings.Vars,
			PresetMetadata: settings.PresetMetadata,
		},
	})
	if err != nil {
		return "", "", err
	}
	data := payload(sample, sampleEvent(event, test))
	renderedTitle, err = title.Render(data.Data(""))
	if err != nil {
		return "", "", signal.InvalidField("title", err.Error())
	}

	body, err := bodyTemplate(kind, settings.Body)
	if err != nil {
		return "", "", signal.InvalidField("body", err.Error())
	}

	rendered, err := body.Render(data.Data(renderedTitle))
	if err != nil {
		return "", "", signal.InvalidField("body", err.Error())
	}

	if len(rendered) > maxPreviewBodyBytes || len(renderedTitle) > maxPreviewTitleBytes {
		return "", "", fmt.Errorf("%w: preview exceeds size limit", signal.ErrInvalid)
	}

	if kind == signal.ReceiverWebhook {
		// Match delivery normalization without trimming whitespace from email bodies.
		rendered = bytes.TrimSpace(rendered)
	}

	return renderedTitle, string(rendered), nil
}

// bodyTemplate parses a receiver body using the same defaults and helpers for previews and delivery.
func bodyTemplate(kind signal.ReceiverKind, source string) (*templates.Template, error) {
	var fallback string
	switch kind {
	case signal.ReceiverWebhook:
		fallback = presets.WebhookBody
	case signal.ReceiverEmail:
		fallback = presets.EmailBody
	default:
		return nil, signal.InvalidField("kind", "Unknown receiver type.")
	}
	return templates.ParseTemplate("body", cmp.Or(source, fallback), notificationFuncs, templates.WithMissingKey(templates.MissingKeyZero))
}

// ValidatePresetTemplates checks template syntax without requiring configured destinations or variables.
func ValidatePresetTemplates(kind signal.ReceiverKind, preset presets.Preset) error {
	if _, err := titleTemplate(preset.Title); err != nil {
		return err
	}
	_, err := bodyTemplate(kind, preset.Body)
	return err
}

// validDiagnosticCharacter accepts ASCII letters and, after the first character, digits, underscores and hyphens.
func validDiagnosticCharacter(index int, c rune) bool {
	if ascii.IsLetter(c) {
		return true
	}
	return index > 0 && (ascii.IsDigit(c) || c == '_' || c == '-')
}

// hasTestTitlePrefix reports whether a title is already marked as a test notification.
func hasTestTitlePrefix(title string) bool {
	return title == "[TEST]" ||
		strings.HasPrefix(title, "[TEST] ")
}
