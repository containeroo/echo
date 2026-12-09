// Package secret defines named credentials and their safe resolution boundary.
package secret

import (
	"context"
	"errors"
	"strings"
)

const (
	// maxNameLength bounds scope-local secret names.
	maxNameLength = 64
	// maxFileNameLength bounds mounted secret filenames.
	maxFileNameLength = 255
)

// Source selects the storage or deployment binding for a credential.
type Source string

const (
	// Encrypted stores a value in the encrypted database.
	Encrypted Source = "encrypted"
	// Environment binds an explicitly provisioned environment variable.
	Environment Source = "env"
	// File binds a file beneath the dedicated secret mount.
	File Source = "file"
	// MaxValueSize bounds credential and external source values.
	MaxValueSize = 8192
)

var (
	// ErrInvalid identifies an invalid credential definition or reference.
	ErrInvalid = errors.New("invalid secret configuration")
	// ErrUnavailable identifies a missing or unreadable credential without exposing its value.
	ErrUnavailable = errors.New("secret unavailable")
	// ErrInUse identifies credentials still referenced by receivers.
	ErrInUse = errors.New("secret is used by a receiver")
	// ErrExists identifies duplicate names within a scope.
	ErrExists = errors.New("secret name already exists")
)

// Entry exposes only safe metadata to the browser.
type Entry struct {
	// Name is the immutable scope-local reference name.
	Name string
	// Source identifies the credential provider.
	Source Source
	// UsedBy counts receivers referencing the credential.
	UsedBy int64
	// Receivers identifies the referencing receivers within the authorized scope.
	Receivers []ReceiverReference
}

// ReceiverReference contains only the metadata needed to navigate to a referencing receiver.
type ReceiverReference struct {
	// ID identifies the receiver.
	ID string `json:"id"`
	// Name is the receiver's display name.
	Name string `json:"name"`
	// Slug is the receiver browser identifier.
	Slug string `json:"slug"`
}

// PathIdentifier prefers the receiver slug for navigation.
func (r ReceiverReference) PathIdentifier() string {
	if r.Slug != "" {
		return r.Slug
	}
	return r.ID
}

// Input holds a new value or deployment binding supplied by an authorized editor.
type Input struct {
	// Name is the scope-local reference name.
	Name string
	// Source selects the provider; rotation keeps the existing provider.
	Source Source
	// Value contains the replacement credential or external binding, returned only by explicit authorized reads.
	Value string
}

// MetadataReader reads safe credential metadata within the authorized scope.
type MetadataReader interface {
	// Secrets lists visible credential metadata.
	Secrets(context.Context) ([]Entry, error)
	// SecretMetadata reads one visible credential without its value.
	SecretMetadata(context.Context, string) (Entry, error)
}

// Mutations manages stored credentials without returning their values.
type Mutations interface {
	CreateSecret(context.Context, Input) error
	RotateSecret(context.Context, string, string) error
	DeleteSecret(context.Context, string) error
}

// Repository adds explicit credential reads to metadata and mutations.
type Repository interface {
	MetadataReader
	Mutations
	SecretValue(context.Context, string) (string, error)
}

// ValidName accepts a short lowercase reference name without path or expression syntax.
func ValidName(name string) bool {
	return len(name) > 0 && len(name) <= maxNameLength && strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

// Validate checks the provider-specific definition without resolving external values.
func Validate(input Input) error {
	if !ValidName(input.Name) || !validInputValue(input.Value) {
		return ErrInvalid
	}
	switch input.Source {
	case Encrypted:
		return nil
	case Environment:
		if validEnvironmentBinding(input.Value) {
			return nil
		}
	case File:
		if validFileBinding(input.Value) {
			return nil
		}
	}
	return ErrInvalid
}

// validInputValue accepts nonblank credential values within the size limit.
func validInputValue(value string) bool {
	return len(value) <= MaxValueSize && strings.TrimSpace(value) != ""
}

// validEnvironmentBinding accepts only explicitly named Echo secret variables.
func validEnvironmentBinding(value string) bool {
	const prefix = "ECHO_SECRET_"
	return strings.HasPrefix(value, prefix) && len(value) > len(prefix) && strings.Trim(value, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") == ""
}

// validFileBinding accepts bounded, non-hidden filenames without directory separators.
func validFileBinding(value string) bool {
	return len(value) <= maxFileNameLength && !strings.HasPrefix(value, ".") && strings.Trim(value, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-") == ""
}
