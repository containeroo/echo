package secret

import (
	"slices"
	"strings"

	"github.com/containeroo/echo/pkg/ascii"
)

// environmentNameStart contains the permitted first characters of an environment name.
const environmentNameStart = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_"

// EnvironmentPolicy defines the environment binding rules shared with the browser.
type EnvironmentPolicy struct {
	// InitialCharacters contains permitted first characters.
	InitialCharacters string `json:"initial_characters"`
	// Characters contains permitted characters throughout the name.
	Characters string `json:"characters"`
	// MaxLength bounds the ASCII name length.
	MaxLength int `json:"max_length"`
	// ReservedNames contains forbidden names, compared case-insensitively.
	ReservedNames []string `json:"reserved_names"`
	// ReservedPrefixes contains protected namespaces, compared case-insensitively.
	ReservedPrefixes []string `json:"reserved_prefixes"`
	// AllowedPrefixes contains exceptions that require a nonempty suffix.
	AllowedPrefixes []string `json:"allowed_prefixes"`
	// ReservedPrefixMessage explains how to choose a name outside protected namespaces.
	ReservedPrefixMessage string `json:"reserved_prefix_message"`
}

// environmentPolicy defines the authoritative environment binding restrictions.
var environmentPolicy = EnvironmentPolicy{
	InitialCharacters: environmentNameStart,
	Characters:        environmentNameStart + "0123456789",
	MaxLength:         MaxValueSize,
	ReservedNames: []string{
		"PATH",
		"HOME",
		"USER",
		"LOGNAME",
		"SHELL",
		"PWD",
		"HOSTNAME",
	},
	ReservedPrefixes: []string{"ECHO__"},
	AllowedPrefixes:  []string{"ECHO__SECRET_"},
}

// EnvironmentBindingPolicy returns an independent snapshot of the authoritative rules.
func EnvironmentBindingPolicy() EnvironmentPolicy {
	policy := environmentPolicy
	policy.ReservedNames = slices.Clone(policy.ReservedNames)
	policy.ReservedPrefixes = slices.Clone(policy.ReservedPrefixes)
	policy.AllowedPrefixes = slices.Clone(policy.AllowedPrefixes)
	policy.ReservedPrefixMessage = policy.reservedPrefixMessage()

	return policy
}

// reservedPrefixMessage describes protected namespaces and their permitted exceptions.
func (p EnvironmentPolicy) reservedPrefixMessage() string {
	return "Environment variables starting with " + strings.Join(p.ReservedPrefixes, ", ") +
		" are reserved for application configuration. Use " + strings.Join(p.AllowedPrefixes, ", ") +
		" or a variable outside the reserved namespace."
}

// Validate checks name syntax and protected namespaces without reading the environment.
func (p EnvironmentPolicy) Validate(name string) error {
	if !p.validName(name) {
		return ErrInvalid
	}

	// Normalize only for policy comparison, never for credential lookup.
	name = strings.ToUpper(name)
	if slices.Contains(p.ReservedNames, name) || slices.Contains(p.AllowedPrefixes, name) {
		return ErrInvalid
	}

	if hasEnvironmentPrefix(name, p.AllowedPrefixes) {
		return nil
	}

	if hasEnvironmentPrefix(name, p.ReservedPrefixes) {
		return ErrInvalid
	}

	return nil
}

// validName checks the length and permitted ASCII characters defined by the policy.
func (p EnvironmentPolicy) validName(name string) bool {
	if len(name) == 0 || len(name) > p.MaxLength {
		return false
	}

	if strings.IndexByte(p.InitialCharacters, name[0]) < 0 {
		return false
	}

	return ascii.All(name, func(c byte) bool {
		return strings.IndexByte(p.Characters, c) >= 0
	}, "")
}

// hasEnvironmentPrefix reports whether a normalized name belongs to a listed namespace.
func hasEnvironmentPrefix(name string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool {
		return strings.HasPrefix(name, prefix)
	})
}
