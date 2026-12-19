package endpoint

import (
	"bytes"
	"context"
	_ "embed"
	"html/template"
	"net/http"
	"strings"
	"unicode"

	"github.com/containeroo/echo/internal/status"
)

// badgeKind identifies an SVG resource on the public listener.
type badgeKind string

const (
	// stateBadge displays the live monitoring state.
	stateBadge badgeKind = "status.svg"
	// availabilityBadge displays the percentage of covered time online.
	availabilityBadge badgeKind = "availability.svg"
)

// StatusBadge validates the resource before querying the public projection.
func StatusBadge(reader status.Reader) http.HandlerFunc {
	return statusResponse(func(ctx context.Context, w http.ResponseWriter, key, file string) error {
		kind := badgeKind(file)
		if kind != stateBadge && kind != availabilityBadge {
			return status.ErrNotFound
		}

		item, err := reader.Lookup(ctx, key, kind == availabilityBadge)
		if err != nil {
			return err
		}

		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Header().Set("Cache-Control", statusCachePolicy)
		return badgeTemplate.ExecuteTemplate(w, "badge", kind.design(item))
	})
}

// badgeSource keeps the same SVG geometry in public responses and editable previews.
//
//go:embed badge.svg
var badgeSource string

// badgeTemplate renders an isolated, escaped SVG document.
var badgeTemplate = template.Must(template.New("svg").Parse(badgeSource))

// badgeDesign describes one compact label and value pair.
type badgeDesign struct {
	// ID scopes gradients and clip paths when both previews share a page.
	ID string
	// Label is the public name selected by the manager.
	Label string
	// Value is the formatted state or availability.
	Value string
	// Color fills the value segment.
	Color string
	// LabelWidth is the target text length in pixels.
	LabelWidth int
	// ValueWidth includes padding on both sides of the value.
	ValueWidth int
	// ValueCenter is measured from the right edge.
	ValueCenter int
	// Width includes the Echo mark and both segments.
	Width int
}

// design sizes the two segments independently to avoid excess space on short badges.
func (kind badgeKind) design(item status.Summary) badgeDesign {
	d := badgeDesign{ID: "echo-state", Label: item.Label, Value: item.State, Color: stateColor(item.State)}
	if kind == availabilityBadge {
		d.ID = "echo-availability"
		d.Value = percentage(item.Availability)
		d.Color = "#2467bd"
		if item.Availability == nil {
			d.Color = "#697384"
		}
	}

	d.LabelWidth = badgeTextWidth(d.Label)
	d.ValueWidth = badgeTextWidth(d.Value) + 14
	d.ValueCenter = d.ValueWidth / 2
	d.Width = 30 + d.LabelWidth + d.ValueWidth
	return d
}

// badgeTextWidth estimates proportional 11px text without requiring system fonts.
func badgeTextWidth(text string) int {
	width := 0
	for _, r := range text {
		switch {
		case unicode.IsMark(r):
			continue
		case strings.ContainsRune(" .,:;!|'ilI", r):
			width += 3
		case strings.ContainsRune("frt-/", r):
			width += 5
		case strings.ContainsRune("MWmw@%", r):
			width += 10
		case r >= 0x2e80:
			width += 11
		case unicode.IsUpper(r):
			width += 8
		default:
			width += 7
		}
	}
	return max(width, 1)
}

// preview encodes exactly the same SVG as the public badge for local display.
func (d badgeDesign) preview() (template.URL, error) {
	var svg bytes.Buffer
	if err := badgeTemplate.ExecuteTemplate(&svg, "badge", d); err != nil {
		return "", err
	}
	return svgDataURL(svg.String()), nil
}

// stateColor distinguishes running, missing and pending monitoring.
func stateColor(state string) string {
	switch state {
	case "active":
		return "#138552"
	case "missing":
		return "#ce343c"
	case "waiting":
		return "#a56203"
	default:
		return "#697384"
	}
}
