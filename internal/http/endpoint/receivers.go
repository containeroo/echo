package endpoint

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
)

// receiverEditorQueries reads metadata and explicitly authorized editable settings.
type receiverEditorQueries interface {
	signal.ReceiverQueries
	Receiver(context.Context, string) (signal.Receiver, error)
	ReceiverByPath(context.Context, string) (signal.Receiver, error)
}

// signalEditorQueries supplies signal definitions and receiver choices.
type signalEditorQueries interface {
	signal.SignalQueries
	signal.ReceiverQueries
}

// Receivers renders the configured notification receivers.
func Receivers(repo receiverEditorQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		receivers, err := repo.Receivers(r.Context())
		if err != nil {
			p.failure(r, w, err, "Unable to load receivers.")
			return
		}

		data := receiversData{
			Page:           "receivers",
			Title:          "Receivers",
			User:           currentUser(r).Name,
			Receivers:      receivers,
			Presets:        p.presets,
			ReceiverCreate: strings.HasSuffix(r.URL.Path, "/receivers/new"),
		}

		if !loadReceiverSecrets(p, w, r, &data) {
			return
		}

		if !loadReceiverEdit(repo, p, w, r, &data) {
			return
		}

		p.render(r, w, http.StatusOK, &data)
	}
}

// loadReceiverSecrets loads optional secret metadata without disclosing inaccessible values.
func loadReceiverSecrets(p *Pages, w http.ResponseWriter, r *http.Request, data *receiversData) bool {
	var err error
	data.Secrets, err = p.secrets.Secrets(r.Context())
	if err != nil && !errors.Is(err, group.ErrForbidden) {
		p.failure(r, w, errors.New("secret metadata unavailable"), "Unable to load secret references.")
		return false
	}

	return true
}

// editorResourceID prefers the matched browser path over a legacy edit query parameter.
func editorResourceID(r *http.Request) string {
	if id := r.PathValue("id"); id != "" {
		return id
	}
	return r.URL.Query().Get("edit")
}

// loadReceiverEdit loads the selected receiver or writes the appropriate error response.
func loadReceiverEdit(repo receiverEditorQueries, p *Pages, w http.ResponseWriter, r *http.Request, data *receiversData) bool {
<<<<<<< HEAD
	id := r.PathValue("id")
	if id == "" {
		id = r.URL.Query().Get("edit")
	}
=======
	id := editorResourceID(r)
>>>>>>> a333fe9 (fixup! feat(resources): generate browser slugs and default ping aliases automatically)
	if id == "" {
		return true
	}
	receiver, err := repo.ReceiverByPath(r.Context(), id)
	switch {
	case errors.Is(err, group.ErrForbidden):
		p.Problem(r, w, http.StatusForbidden, "Receiver access denied.")
	case errors.Is(err, signal.ErrUnknown):
		p.Problem(r, w, http.StatusNotFound, "Receiver not found.")
	case err != nil:
		p.failure(r, w, err, "Unable to load receiver settings.")
	default:
		if canonicalResourceRedirect(p, w, r, scopePath(r)+"/receivers/"+receiver.PathIdentifier()+"/edit") {
			return false
		}
		data.ReceiverEdit = &receiver
		return true
	}

	return false
}

// SignalForm renders the signal editor with receiver choices.
func SignalForm(repo signalEditorQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		receivers, err := repo.Receivers(r.Context())
		if err != nil {
			p.failure(r, w, err, "Unable to load receivers.")
			return
		}

		data := signalFormData{
<<<<<<< HEAD
			layoutData: layoutData{
				Page:  "signal-form",
				Title: "Create signal",
				User:  currentUser(r).Name,
			},
=======
			Page:      "signal-form",
			Title:     "Create signal",
			User:      currentUser(r).Name,
>>>>>>> a333fe9 (fixup! feat(resources): generate browser slugs and default ping aliases automatically)
			Receivers: receivers,
		}

		if !loadSignalEdit(repo, p, w, r, &data) {
			return
		}

		p.render(r, w, http.StatusOK, &data)
	}
}

// loadSignalEdit loads the selected signal and switches the editor to edit mode.
func loadSignalEdit(repo signal.SignalQueries, p *Pages, w http.ResponseWriter, r *http.Request, data *signalFormData) bool {
<<<<<<< HEAD
	id := r.PathValue("id")
	if id == "" {
		id = r.URL.Query().Get("edit")
	}
	if id == "" {
=======
	id := editorResourceID(r)
	if id == "" {
>>>>>>> a333fe9 (fixup! feat(resources): generate browser slugs and default ping aliases automatically)
		if strings.HasSuffix(r.URL.Path, "/signals/configure") {
			canonicalResourceRedirect(p, w, r, scopePath(r)+"/signals/new")
			return false
		}
		return true
	}
	record, err := repo.SignalByPath(r.Context(), id)
	if errors.Is(err, signal.ErrUnknown) {
		p.Problem(r, w, http.StatusNotFound, "Signal not found.")
		return false
	}
	if err != nil {
		p.failure(r, w, err, "Unable to load signal.")
		return false
	}

	if canonicalResourceRedirect(p, w, r, scopePath(r)+"/signals/"+record.PathIdentifier()+"/edit") {
		return false
	}
	data.SignalEdit = &record
	data.Title = "Edit signal"

	return true
}

// maxReceiverFormBodySize accommodates encoded image uploads and receiver configuration.
const maxReceiverFormBodySize = 5 * 1024 * 1024

// SaveReceiver validates submitted receiver settings and saves the receiver.
func SaveReceiver(repo signal.ReceiverMutations, p *Pages) http.HandlerFunc {
	return saveForm(p, "/receivers", maxReceiverFormBodySize, func(r *http.Request, id string) (string, error) {
		form := r.PostForm
		kind := signal.ReceiverKind(form.Get("kind"))

		cfg, err := receiverSettings(kind, form)
		if err != nil {
			return "", err
		}

		events := form.Get("notify_on")

		receiver := signal.Receiver{
			ID:             id,
			Name:           strings.TrimSpace(form.Get("name")),
			Description:    strings.TrimSpace(form.Get("description")),
			Kind:           kind,
			Settings:       cfg,
			KeepSigningKey: kind == signal.ReceiverWebhook && form.Get("key_action") == "keep",
			Icon:           form.Get("icon"),
			SkipMissing:    events != "both" && events != "missing",
			SkipRestored:   events != "both" && events != "restored",
		}

		receiver.IconData, err = decodeIconForm(form.Get("icon_data"))
		if err != nil {
			return "", err
		}

		if err := signal.ValidateReceiverPreferences(receiver, p.icons); err != nil {
			return "", err
		}

		_, err = repo.SaveReceiver(r.Context(), receiver)

		return "", err
	})
}

// receiverSettings converts the submitted form into typed delivery settings.
func receiverSettings(kind signal.ReceiverKind, form url.Values) (signal.ReceiverSettings, error) {
	cfg := signal.ReceiverSettings{
		Body:   form.Get("body"),
		Title:  form.Get("title"),
		Preset: form.Get("preset"),
	}

	vars, err := variableFields(form["var_name"], form["var_value"])
	if err != nil {
		return cfg, err
	}

	cfg.Vars = vars
	if raw := form.Get("preset_metadata"); raw != "" {
		var metadata signal.PresetMetadata
		if err := json.Unmarshal([]byte(raw), &metadata); err != nil {
			return cfg, signal.InvalidField("preset_metadata", "Invalid preset metadata.")
		}
		cfg.PresetMetadata = &metadata
	}

	if err := signal.ValidatePresetVariables(cfg); err != nil {
		return cfg, err
	}

	switch kind {
	case signal.ReceiverWebhook:
		return webhookSettings(cfg, form)
	case signal.ReceiverEmail:
		return emailSettings(cfg, form)
	default:
		return cfg, signal.InvalidField("kind", "Unknown receiver type.")
	}
}

// webhookSettings parses HTTP transport, response matching, signing and header fields.
func webhookSettings(cfg signal.ReceiverSettings, form url.Values) (signal.ReceiverSettings, error) {
	cfg.URL = form.Get("url")
	cfg.Method = form.Get("method")
	response, err := responseFields(form)
	cfg.Response = response
	if err != nil {
		return cfg, err
	}

	key, err := signingKeyFromForm(form)
	if err != nil {
		return cfg, err
	}
	cfg.SigningKey = key

	headers, err := headerFields(form["header_name"], form["header_value"])
	cfg.Headers = headers

	return cfg, err
}

// emailSettings parses SMTP transport settings and comma-separated recipients.
func emailSettings(cfg signal.ReceiverSettings, form url.Values) (signal.ReceiverSettings, error) {
	port, err := strconv.Atoi(form.Get("port"))
	if err != nil {
		return cfg, signal.InvalidField("port", "Enter a valid SMTP port.")
	}

	cfg.Port = port
	cfg.Host = form.Get("host")
	cfg.From = form.Get("from")
	cfg.User = form.Get("user")
	cfg.Password = form.Get("password")
	cfg.TLS = form.Get("tls")

	for address := range strings.SplitSeq(form.Get("to"), ",") {
		cfg.To = append(cfg.To, strings.TrimSpace(address))
	}

	return cfg, nil
}

// headerFields normalizes webhook headers and rejects incomplete or duplicate entries.
func headerFields(names, values []string) (map[string]string, error) {
	if len(names) != len(values) {
		return nil, signal.InvalidField("header_name", "Incomplete webhook header row.")
	}

	headers := make(map[string]string, len(names))
	for i, raw := range names {
		name := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(raw))
		value := values[i]
		if name == "" && value == "" {
			continue
		}
		if name == "" {
			return nil, signal.InvalidField("header_name", fmt.Sprintf("Enter a name for header row %d.", i+1))
		}

		if _, exists := headers[name]; exists {
			return nil, signal.InvalidField("header_name", fmt.Sprintf("Header %q appears more than once.", name))
		}

		headers[name] = value
	}

	return headers, nil
}

// TestReceiver sends a saved receiver's test notification and reports only safe delivery results.
func TestReceiver(test func(context.Context, string, signal.EventKind) error, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if test == nil {
			p.formProblem(r, w, http.StatusServiceUnavailable, "Receiver testing is unavailable.", nil)
			return
		}

		if err := parseForm(w, r); err != nil {
			p.formProblem(r, w, http.StatusBadRequest, "Choose Missing or Signal restored.", nil)
			return
		}

		kind := signal.EventKind(r.PostForm.Get("event"))
		if !kind.Notifies() {
			p.formProblem(r, w, http.StatusBadRequest, "Choose Missing or Signal restored.", nil)
			return
		}
		err := test(r.Context(), r.PathValue("id"), kind)

		switch {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, signal.ErrInvalid):
			p.formProblem(r, w, http.StatusBadRequest, "Invalid receiver ID.", nil)
		case errors.Is(err, group.ErrForbidden):
			p.formProblem(r, w, http.StatusForbidden, "Receiver access denied.", nil)
		case errors.Is(err, signal.ErrUnknown):
			p.formProblem(r, w, http.StatusNotFound, "Receiver not found.", nil)
		case errors.Is(err, secret.ErrUnavailable):
			p.formProblem(r, w, http.StatusBadGateway, "A receiver secret is unavailable. Check its configuration.", nil)
		case errors.Is(err, signal.ErrTestDelivery):
			p.formProblem(r, w, http.StatusBadGateway, testReceiverMessage(err), nil)
		default:
			// Delivery errors may contain destination credentials; never log or return them.
			p.formProblem(r, w, http.StatusInternalServerError, "Unable to test receiver.", nil)
		}
	}
}

// testReceiverMessage formats only safe structured delivery diagnostics.
func testReceiverMessage(err error) string {
	var delivery *signal.TestDeliveryError
	if !errors.As(err, &delivery) || !signal.ValidHTTPStatusCode(delivery.StatusCode) {
		return "Test notification failed. Check the saved receiver settings and destination."
	}

	if !delivery.ResponseRejected {
		return fmt.Sprintf("Test notification failed (HTTP %d). Check response validation and the destination.", delivery.StatusCode)
	}

	if delivery.ErrorCode == "" {
		return fmt.Sprintf("Response validation failed (HTTP %d).", delivery.StatusCode)
	}

	return fmt.Sprintf("Response validation failed (HTTP %d): %s.", delivery.StatusCode, delivery.ErrorCode)
}

// variableFields preserves case-sensitive names and rejects incomplete or duplicate rows.
func variableFields(names, values []string) (map[string]string, error) {
	if len(names) != len(values) {
		return nil, signal.InvalidField("var_name", "Incomplete template variable row.")
	}

	vars := make(map[string]string, len(names))
	for i, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" && values[i] == "" {
			continue
		}

		if name == "" {
			return nil, signal.InvalidField("var_name", "Enter a variable name.")
		}

		if _, exists := vars[name]; exists {
			return nil, signal.InvalidField("var_name", "Duplicate template variable name.")
		}

		vars[name] = values[i]
	}

	return vars, nil
}

// responseFields parses and validates the configured response matcher.
func responseFields(form url.Values) (signal.ResponseRule, error) {
	var rule signal.ResponseRule

	codes, err := responseStatusCodes(form.Get("response_codes"))
	if err != nil {
		return rule, err
	}
	rule.StatusCodes = codes

	switch form.Get("response_mode") {
	case "", "none":
	case "text":
		rule.Text, err = responseTextFields(form)
	case "json":
		rule.JSON, err = responseJSONFields(form)
	default:
		return rule, signal.InvalidField("response_mode", "Choose a response matcher.")
	}

	if err != nil {
		return rule, err
	}

	if err := rule.Rule().Validate(); err != nil {
		return rule, signal.InvalidField("response_mode", err.Error())
	}

	return rule, nil
}

// responseStatusCodes parses the comma-separated HTTP status codes.
func responseStatusCodes(value string) ([]int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}

	var codes []int

	for raw := range strings.SplitSeq(value, ",") {
		code, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || !signal.ValidHTTPStatusCode(code) {
			message := fmt.Sprintf(
				"Enter comma-separated HTTP status codes (%d–%d).",
				signal.MinHTTPStatusCode,
				signal.MaxHTTPStatusCode,
			)
			return nil, signal.InvalidField("response_codes", message)
		}

		codes = append(codes, code)
	}

	return codes, nil
}

// responseTextFields parses the selected text matching operator.
func responseTextFields(form url.Values) (*signal.ResponseText, error) {
	value := form.Get("response_text")

	switch form.Get("response_operator") {
	case "equals":
		return &signal.ResponseText{Equals: &value}, nil
	case "contains":
		return &signal.ResponseText{Contains: &value}, nil
	default:
		return nil, signal.InvalidField("response_operator", "Choose Equals or Contains.")
	}
}

// responseJSONFields parses the JSON pointer and expected value.
func responseJSONFields(form url.Values) (*signal.ResponseJSON, error) {
	value := json.RawMessage(form.Get("response_equals"))
	if !json.Valid(value) {
		return nil, signal.InvalidField(
			"response_equals",
			"Enter a valid JSON value, including quotes for strings.",
		)
	}

	return &signal.ResponseJSON{
		Pointer:      form.Get("response_pointer"),
		Equals:       value,
		ErrorPointer: form.Get("response_error_pointer"),
	}, nil
}

// receiverPreviewInput holds unsaved templates and simulation settings.
type receiverPreviewInput struct {
	// Kind identifies the receiver adapter.
	Kind signal.ReceiverKind `json:"kind"`
	// Title is the editable title template.
	Title string `json:"title"`
	// Body is the editable body template.
	Body string `json:"body"`
	// Vars contains only presentation variables.
	Vars map[string]string `json:"vars"`
	// Event identifies the simulated lifecycle transition.
	Event signal.EventKind `json:"event"`
}

// receiverPreviewResponse contains rendered notification templates.
type receiverPreviewResponse struct {
	// Title is the rendered title.
	Title string `json:"title"`
	// Body is the rendered payload.
	Body string `json:"body"`
}

// ReceiverPreview renders unsaved templates with synthetic data without delivering a notification.
func ReceiverPreview(w http.ResponseWriter, r *http.Request) {
	var input receiverPreviewInput
	if !apiDecode(w, r, &input) {
		return
	}

	title, body, err := notification.Preview(input.Kind, signal.ReceiverSettings{
		Title: input.Title,
		Body:  input.Body,
		Vars:  input.Vars,
	}, input.Event, false)
	if err != nil {
		// Do not expose arbitrary template output or configuration in errors.
		message := "Unable to render template. Check the title, body and variables."
		if field, ok := errors.AsType[*signal.FieldError](err); ok {
			message = "Unable to render " + field.Field + " template or field. Check its syntax and variables."
		}
		apiJSON(w, http.StatusBadRequest, errorResponse{Error: message})
		return
	}

	apiJSON(w, http.StatusOK, receiverPreviewResponse{Title: title, Body: body})
}

// decodeIconForm extracts bounded image bytes without trusting the browser MIME type.
func decodeIconForm(value string) ([]byte, error) {
	if value == "" {
		return nil, nil
	}

	header, encoded, ok := strings.Cut(value, ",")
	if !ok || !validIconDataURL(header, encoded) {
		return nil, signal.InvalidField("icon_data", "Invalid or oversized image upload.")
	}

	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > icon.MaxUploadBytes {
		return nil, signal.InvalidField("icon_data", "Invalid or oversized image upload.")
	}

	return data, nil
}

// validIconDataURL checks the image data URL envelope and bounds the encoded payload.
func validIconDataURL(header, encoded string) bool {
	return strings.HasPrefix(header, "data:image/") &&
		strings.HasSuffix(header, ";base64") &&
		len(encoded) <= base64.StdEncoding.EncodedLen(icon.MaxUploadBytes)
}
