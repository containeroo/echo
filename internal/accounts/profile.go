package accounts

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxEmailLength defines the max email length.
	maxEmailLength = 320
)

// MaxDisplayNameLength bounds display names in Unicode code points.
const MaxDisplayNameLength = 100

// Profile stores provider attributes independently of user-chosen presentation.
type Profile struct {
	// Email is the last nonblank email asserted by a verified external provider.
	Email string
	// DisplayName is the last nonblank display name asserted by a verified external provider.
	DisplayName string
	// DisplayNameOverride is the account owner's optional preferred name.
	DisplayNameOverride string
}

// Label returns the effective display name without changing the account identifier.
func (p Profile) Label(username string) string {
	if p.DisplayNameOverride != "" {
		return p.DisplayNameOverride
	}
	if p.DisplayName != "" {
		return p.DisplayName
	}
	if username != "" {
		return username
	}
	return p.Email
}

// ValidDisplayName accepts empty names for resetting the override and rejects unsafe control characters.
func ValidDisplayName(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > MaxDisplayNameLength {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) == -1
}

// UpdateDisplayName saves only the authenticated account's presentation preference.
func (s *Service) UpdateDisplayName(ctx context.Context, actor User, value string) error {
	value = strings.TrimSpace(value)
	if actor.Name == "" || !ValidDisplayName(value) {
		return ErrInvalidLocalInput
	}
	return accountOperationError(s.repository.SaveDisplayNameOverride(ctx, actor.Name, value))
}

// SyncExternalProfile updates presentation metadata only for a verified, linked identity.
func (s *Service) SyncExternalProfile(ctx context.Context, actor User, email, name string) error {
	email = strings.TrimSpace(email)
	name = strings.TrimSpace(name)
	if !ValidDisplayName(name) {
		name = ""
	}
	if !utf8.ValidString(email) || len(email) > maxEmailLength || strings.IndexFunc(email, unicode.IsControl) >= 0 {
		email = ""
	}
	if email == "" && name == "" {
		return nil
	}
	return s.repository.SyncExternalProfile(ctx, IdentityLink{
		Issuer:   actor.Issuer,
		Subject:  actor.Subject,
		Username: actor.Name,
	}, email, name)
}
