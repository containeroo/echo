// Package status defines the publication policy and the minimal public read model.
package status

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxStatusLabelLength defines the max status label length.
	maxStatusLabelLength = 48
)

// Visibility controls whether a signal has a link and appears in its group.
type Visibility string

const (
	// Private removes the publication completely.
	Private Visibility = "private"
	// Unlisted allows access only through a shared link.
	Unlisted Visibility = "unlisted"
	// Public includes the publication on its group's status page.
	Public Visibility = "public"
)

// ErrNotFound deliberately hides the difference between absent and private signals.
var ErrNotFound = errors.New("publication not found")

// Settings is the manager's view of a signal's publication.
type Settings struct {
	// Visibility defaults to private when no publication exists.
	Visibility Visibility
	// Label is explicitly supplied and never falls back to an internal name.
	Label string
	// Key is the revocable identifier shared by the signal page and its badges.
	Key string
	// GroupKey identifies a public group without revealing its internal identifier.
	GroupKey string
}

// Valid rejects unknown visibility modes and labels unsuitable for public display.
func (s Settings) Valid() bool {
	if s.Visibility == Private {
		return true
	}
	return (s.Visibility == Public || s.Visibility == Unlisted) && s.LabelError() == ""
}

// LabelError explains how to correct a public label without blocking revocation.
func (s Settings) LabelError() string {
	if s.Visibility == Private {
		return ""
	}

	if strings.TrimSpace(s.Label) == "" {
		return "Enter a public label to share this signal."
	}
	if !utf8.ValidString(s.Label) || strings.IndexFunc(s.Label, unicode.IsControl) >= 0 {
		return "Use a single line of text without control characters."
	}
	if utf8.RuneCountInString(s.Label) > maxStatusLabelLength {
		return "Use 48 characters or fewer for the public label."
	}

	return ""
}

// Publisher is only available to the authenticated application.
type Publisher interface {
	Publication(context.Context, string) (Settings, error)
	SetPublication(context.Context, string, Settings, bool) error
}

// Summary contains only fields approved for anonymous display.
type Summary struct {
	// Key is the publication identifier, independent of the ping URL.
	Key string
	// Label is the manager-selected public name.
	Label string
	// State is the current monitoring status.
	State string
	// Availability is the percentage of covered time online, absent without coverage.
	Availability *float64
	// WindowSeconds is the reporting period for a published percentage.
	WindowSeconds int64 `json:"-"`
}

// Reader exposes no internal signal records or mutation methods.
type Reader interface {
	Lookup(context.Context, string, bool) (Summary, error)
	Group(context.Context, string) ([]Summary, error)
}
