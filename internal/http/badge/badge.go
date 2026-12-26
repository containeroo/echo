// Package badge renders status badges for public links and browser previews.
package badge

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"io"
	"strings"
	"unicode"

	"github.com/containeroo/echo/internal/status"
	"github.com/containeroo/echo/web"
)

// Kind identifies an SVG resource on the public listener.
type Kind string

const (
	// State displays the live monitoring state.
	State Kind = "status.svg"
	// Availability displays the percentage of covered time online.
	Availability Kind = "availability.svg"
)

// badgeTemplate renders an isolated, escaped SVG document.
var badgeTemplate = template.Must(template.New("svg").Parse(web.StatusBadge))

// Design describes one compact label and value pair.
type Design struct {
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

// Design sizes the two segments independently to avoid excess space on short badges.
func (kind Kind) Design(item status.Summary) Design {
	d := Design{ID: "echo-state", Label: item.Label, Value: item.State, Color: stateColor(item.State)}
	if kind == Availability {
		d.ID = "echo-availability"
		d.Value = Percentage(item.Availability)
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

// Preview encodes exactly the same SVG as the public badge for local display.
func (d Design) Preview() (template.URL, error) {
	var svg bytes.Buffer
	if err := d.Render(&svg); err != nil {
		return "", err
	}
	return SVGDataURL(svg.String()), nil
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

// SVGDataURL encodes bundled or server-rendered SVG as a local image.
func SVGDataURL(svg string) template.URL {
	return template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg)))
}

// Percentage distinguishes a new signal from one with measured downtime.
func Percentage(value *float64) string {
	if value == nil {
		return "N/A"
	}
	return fmt.Sprintf("%.2f%%", *value)
}

// Render writes the escaped SVG for a public badge or a preview.
func (d Design) Render(w io.Writer) error {
	return badgeTemplate.ExecuteTemplate(w, "badge", d)
}
