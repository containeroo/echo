package frontend

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// receiverDetailQueries keeps metadata reads independent of access to decrypted settings.
type receiverDetailQueries interface {
	Signals(context.Context) ([]signal.Record, error)
	History(context.Context, signal.HistoryQuery) (signal.HistoryPage, error)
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

		tab := r.URL.Query().Get("tab")
		if tab == "" {
			tab = "overview"
		}
		before, err := signal.ParseHistoryCursor(r.URL.Query().Get("before"))
		if err != nil || (tab != "overview" && tab != "signals" && tab != "activity") {
			p.Problem(r, w, http.StatusBadRequest, "Invalid receiver view.")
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
			Detail:       &receiver,
			DetailTab:    tab,
			Inspect:      true,
			ReceiverEdit: &record,
		}
		if err := loadInspectionSettings(r.Context(), repo, receiver, &data); err != nil {
			p.failure(r, w, err, "Unable to load receiver configuration.")
			return
		}

		if err := loadReceiverActivity(r.Context(), repo, &data, before); err != nil {
			p.failure(r, w, err, "Unable to load receiver activity.")
			return
		}

		p.render(r, w, http.StatusOK, &data)
	}
}

// loadReceiverActivity limits global administration to signals visible to the current actor.
func loadReceiverActivity(ctx context.Context, repo receiverDetailQueries, data *receiversData, before signal.HistoryCursor) error {
	scope := group.FromContext(ctx)
	if scope.Global {
		ctx = group.WithScope(ctx, group.Scope{Actor: scope.Actor})
	}

	query := signal.HistoryQuery{ReceiverID: data.Detail.ID, Kind: signal.HistoryNotifications}
	latest, err := repo.History(ctx, query)
	if err != nil {
		return err
	}

	if len(latest.Entries) > 0 {
		data.LastDelivery = &latest.Entries[0]
	}
	switch data.DetailTab {
	case "activity":
		data.Timeline = latest
		if !before.At.IsZero() {
			query.Before = before
			data.Older = true
			data.Timeline, err = repo.History(ctx, query)
		}
	case "signals":
		var records []signal.Record
		records, err = repo.Signals(ctx)
		for _, record := range records {
			if slices.Contains(record.Receivers, data.Detail.ID) {
				data.LinkedSignals = append(data.LinkedSignals, record)
			}
		}
	}
	return err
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
