package api

import (
	"net/http"

	response "github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/signal"
)

// maxReceiverAPIRequestBodySize bounds receiver JSON including uploaded artwork.
const maxReceiverAPIRequestBodySize = 2 * 1024 * 1024

// receiverInput contains a full receiver definition; delivery settings are write-only.
type receiverInput struct {
	// Name is the receiver display name.
	Name string `json:"name"`
	// Description is optional receiver documentation.
	Description string `json:"description"`
	// Kind selects webhook or email.
	Kind signal.ReceiverKind `json:"kind"`
	// Icon selects a catalog icon or receiver-owned image.
	Icon string `json:"icon"`
	// IconData is optional base64-encoded image data for a custom selection.
	IconData []byte `json:"icon_data,omitempty"`
	// SkipMissing suppresses missing notifications.
	SkipMissing bool `json:"skip_missing"`
	// SkipRestored suppresses restored notifications.
	SkipRestored bool `json:"skip_restored"`
	// KeepSigningKey retains the existing signing credential during updates.
	KeepSigningKey bool `json:"keep_signing_key"`
	// Settings contains the complete delivery configuration.
	Settings receiverSettingsInput `json:"settings"`
}

// receiverSettingsInput gives the existing delivery settings stable JSON names.
type receiverSettingsInput struct {
	// URL is the webhook destination.
	URL string `json:"url"`
	// Method is the webhook method.
	Method string `json:"method"`
	// SigningKey is the optional outbound signing credential.
	SigningKey string `json:"signing_key"`
	// Headers contains outgoing HTTP headers.
	Headers map[string]string `json:"headers"`
	// Host is the SMTP host.
	Host string `json:"host"`
	// Port is the SMTP port.
	Port int `json:"port"`
	// User is the SMTP username.
	User string `json:"user"`
	// Password is the SMTP credential.
	Password string `json:"password"`
	// From is the SMTP sender.
	From string `json:"from"`
	// To lists recipients.
	To []string `json:"to"`
	// TLS selects transport security.
	TLS string `json:"tls"`
	// Title is the notification title or email subject template.
	Title string `json:"title"`
	// Vars holds custom template variables.
	Vars map[string]string `json:"vars"`
	// Preset identifies copied preset metadata.
	Preset string `json:"preset"`
	// PresetMetadata is the copied editor schema, independent of the live catalog.
	PresetMetadata *signal.PresetMetadata `json:"preset_metadata"`
	// Response defines webhook acceptance criteria.
	Response signal.ResponseRule `json:"response"`
	// Body is the notification body template.
	Body string `json:"body"`
}

// receiverResponse exposes receiver metadata without delivery settings.
type receiverResponse struct {
	// Managed indicates that deployment YAML controls the resource.
	Managed bool `json:"managed,omitempty"`
	// ID identifies the receiver.
	ID string `json:"id"`
	// Slug identifies the receiver in its browser editor.
	Slug string `json:"slug"`
	// GroupID identifies the owning group.
	GroupID string `json:"group_id"`
	// Global indicates instance ownership.
	Global bool `json:"global"`
	// Name is the display name.
	Name string `json:"name"`
	// Description explains the destination.
	Description string `json:"description"`
	// Kind selects the delivery adapter.
	Kind signal.ReceiverKind `json:"kind"`
	// Icon identifies the catalog selection or receiver-owned image.
	Icon string `json:"icon"`
	// SkipMissing suppresses missing notifications.
	SkipMissing bool `json:"skip_missing"`
	// SkipRestored suppresses restored notifications.
	SkipRestored bool `json:"skip_restored"`
}

// receiverView exposes only safe receiver metadata, including global availability.
func receiverView(r signal.ReceiverMetadata) receiverResponse {
	return receiverResponse{
		Managed:      r.Managed,
		ID:           r.ID,
		Slug:         r.Slug,
		GroupID:      r.GroupID,
		Global:       r.GroupID == "",
		Name:         r.Name,
		Description:  r.Description,
		Kind:         r.Kind,
		Icon:         r.Icon,
		SkipMissing:  r.SkipMissing,
		SkipRestored: r.SkipRestored,
	}
}

// ListReceivers lists scoped receiver metadata without decrypting credentials.
func (a API) ListReceivers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Signals.Receivers(r.Context())
	if a.apiError(w, r, err) {
		return
	}

	out := make([]receiverResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, receiverView(row))
	}

	response.JSON(w, http.StatusOK, out)
}

// GetReceiver returns metadata only, even for a write-authorized principal.
func (a API) GetReceiver(w http.ResponseWriter, r *http.Request) {
	record, err := a.Signals.ReceiverMetadata(r.Context(), r.PathValue("id"))
	if a.apiError(w, r, err) {
		return
	}

	response.JSON(w, http.StatusOK, receiverView(record))
}

// SaveReceiver validates and persists a complete receiver definition.
func (a API) SaveReceiver(w http.ResponseWriter, r *http.Request) {
	var i receiverInput
	if !response.DecodeJSON(w, r, &i, maxReceiverAPIRequestBodySize) {
		return
	}

	record := i.record(r.PathValue("id"))
	id, err := a.Signals.SaveReceiver(r.Context(), record)
	if a.apiError(w, r, err) {
		return
	}
	a.audit(r, id)

	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}

	response.JSON(w, status, idResponse{ID: id})
}

// DeleteReceiver deletes a receiver only in its actual owner scope.
func (a API) DeleteReceiver(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.apiError(w, r, a.Signals.DeleteReceiver(r.Context(), id)) {
		return
	}
	a.audit(r, id)

	w.WriteHeader(http.StatusNoContent)
}

// record converts the public receiver payload to the domain model.
func (i receiverInput) record(id string) signal.Receiver {
	cfg := i.Settings

	return signal.Receiver{
		ID:             id,
		Name:           i.Name,
		Description:    i.Description,
		Kind:           i.Kind,
		Icon:           i.Icon,
		IconData:       i.IconData,
		SkipMissing:    i.SkipMissing,
		SkipRestored:   i.SkipRestored,
		KeepSigningKey: i.KeepSigningKey,
		Settings: signal.ReceiverSettings{
			URL:            cfg.URL,
			Method:         cfg.Method,
			SigningKey:     cfg.SigningKey,
			Headers:        cfg.Headers,
			Host:           cfg.Host,
			Port:           cfg.Port,
			User:           cfg.User,
			Password:       cfg.Password,
			From:           cfg.From,
			To:             cfg.To,
			TLS:            cfg.TLS,
			Title:          cfg.Title,
			Vars:           cfg.Vars,
			Preset:         cfg.Preset,
			PresetMetadata: cfg.PresetMetadata,
			Response:       cfg.Response,
			Body:           cfg.Body,
		},
	}
}
