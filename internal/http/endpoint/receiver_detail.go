package endpoint

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
)

// receiverDetailData separates visible receiver metadata from settings available to its editors.
type receiverDetailData struct {
	// layoutData supplies the current workspace and navigation.
	layoutData
	// Receiver is visible within the current group or global scope.
	Receiver signal.ReceiverMetadata
	// Settings supplies template and delivery options only after an authorized settings lookup.
	Settings *receiverDisplaySettings
}

// receiverDisplaySettings lists the fields an authorized reader can inspect in the browser.
type receiverDisplaySettings struct {
	// Method is the configured webhook method.
	Method string
	// Signed indicates whether signing is configured.
	Signed bool
	// HeaderNames identifies custom headers without their values.
	HeaderNames []string
	// StatusCodes lists accepted HTTP responses.
	StatusCodes []int
	// TLS selects the SMTP transport security mode.
	TLS string
	// Title is the configured notification title template.
	Title string
	// Body is the configured notification body template.
	Body string
}

// receiverDetailQueries keeps metadata reads independent of access to decrypted settings.
type receiverDetailQueries interface {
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

		data := receiverDetailData{
			Page: "receiver-detail", Title: receiver.Name, User: currentUser(r).Name,
			Receiver: receiver,
		}
		if receiver.CanEdit {
			saved, err := repo.Receiver(r.Context(), receiver.ID)
			if err != nil && !errors.Is(err, group.ErrForbidden) {
				p.failure(r, w, err, "Unable to load receiver configuration.")
				return
			}
			if err == nil {
				settings := saved.Settings
				data.Settings = &receiverDisplaySettings{
					Method:      settings.Method,
					Signed:      settings.SigningKey != "",
					HeaderNames: slices.Sorted(maps.Keys(settings.Headers)),
					StatusCodes: settings.Response.StatusCodes,
					TLS:         settings.TLS,
					Title:       settings.Title,
					Body:        settings.Body,
				}
			}
		}
		p.render(r, w, http.StatusOK, &data)
	}
}
