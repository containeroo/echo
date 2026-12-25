package frontend

import (
	"context"
	"errors"
	"net/http"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// receiverDetailQueries keeps metadata reads independent of access to decrypted settings.
type receiverDetailQueries interface {
	Receivers(context.Context) ([]signal.ReceiverMetadata, error)
	ReceiverMetadata(context.Context, string) (signal.ReceiverMetadata, error)
	Receiver(context.Context, string) (signal.Receiver, error)
}

// ReceiverDetail displays receiver metadata and the configuration visible to its authorized editors.
func ReceiverDetail(repo receiverDetailQueries, p *Pages) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		receiver, err := repo.ReceiverMetadata(r.Context(), r.PathValue("id"))
		if errors.Is(err, signal.ErrUnknown) {
			p.Problem(r, w, http.StatusNotFound, "Receiver not found.")
			return
		}
		if err != nil {
			p.failure(r, w, err, "Unable to load receiver.")
			return
		}

		receivers, err := repo.Receivers(r.Context())
		if err != nil {
			p.failure(r, w, err, "Unable to load receivers.")
			return
		}

		record := signal.Receiver{
			ID: receiver.ID, GroupID: receiver.GroupID, Kind: receiver.Kind, Name: receiver.Name,
			Description: receiver.Description, Icon: receiver.Icon, Managed: receiver.Managed,
			SkipMissing: receiver.SkipMissing, SkipRestored: receiver.SkipRestored,
		}
		data := receiversData{
			Page:         "receivers",
			Title:        receiver.Name,
			User:         currentUser(r).Name,
			Receivers:    receivers,
			Inspect:      true,
			ReceiverEdit: &record,
		}
		if err := loadInspectionSettings(r.Context(), repo, receiver, &data); err != nil {
			p.failure(r, w, err, "Unable to load receiver configuration.")
			return
		}

		p.render(r, w, http.StatusOK, &data)
	}
}

// loadInspectionSettings loads and masks settings only while the caller has edit access.
func loadInspectionSettings(
	ctx context.Context,
	repo receiverDetailQueries,
	receiver signal.ReceiverMetadata,
	data *receiversData,
) error {
	if !receiver.CanEdit {
		return nil
	}

	saved, err := repo.Receiver(ctx, receiver.ID)
	if errors.Is(err, group.ErrForbidden) {
		return nil
	}
	if err != nil {
		return err
	}

	data.ShowSettings = true
	data.ReceiverEdit.Settings = inspectionSettings(saved.Settings)
	return nil
}

// inspectionSettings projects displayable configuration and masks credentials before rendering.
func inspectionSettings(saved signal.ReceiverSettings) signal.ReceiverSettings {
	settings := signal.ReceiverSettings{
		Method:   saved.Method,
		TLS:      saved.TLS,
		Port:     saved.Port,
		Title:    saved.Title,
		Body:     saved.Body,
		Response: saved.Response,
		Headers:  make(map[string]string, len(saved.Headers)),
	}
	for name := range saved.Headers {
		settings.Headers[name] = "••••"
	}
	settings.URL = maskedSetting(saved.URL)
	settings.Host = maskedSetting(saved.Host)
	settings.User = maskedSetting(saved.User)
	settings.Password = maskedSetting(saved.Password)
	settings.SigningKey = maskedSetting(saved.SigningKey)
	settings.From = maskedSetting(saved.From)
	if len(saved.To) > 0 {
		settings.To = []string{"••••"}
	}
	return settings
}

// maskedSetting distinguishes configured credentials and destinations from empty fields.
func maskedSetting(value string) string {
	if value == "" {
		return ""
	}
	return "••••"
}
