package signal

import (
	"maps"
	"strings"

	"github.com/containeroo/echo/internal/secret"
)

// sampleSigningKeyLength sets the length of a harmless placeholder signing key.
const sampleSigningKeyLength = 32

// ResolveReceiverSecrets expands supported settings in a copy, never modifying the stored receiver.
func ResolveReceiverSecrets(r Receiver, expand func(field, value string) (string, error)) (Receiver, error) {
	s := &r.Settings
	switch r.Kind {
	case ReceiverWebhook:
		var err error
		s.URL, err = expand("url", s.URL)
		if err != nil {
			return Receiver{}, err
		}
		s.SigningKey, err = expand("signing_key", s.SigningKey)
		if err != nil {
			return Receiver{}, err
		}
		s.Headers = maps.Clone(s.Headers) // copying the receiver struct alone would still share its header map
		for name, value := range s.Headers {
			s.Headers[name], err = expand("header_value", value)
			if err != nil {
				return Receiver{}, err
			}
		}
	case ReceiverEmail:
		var err error
		s.User, err = expand("user", s.User)
		if err != nil {
			return Receiver{}, err
		}
		s.Password, err = expand("password", s.Password)
		if err != nil {
			return Receiver{}, err
		}
	}
	return r, nil
}

// SampleReceiverSecrets validates syntax and substitutes harmless values for configuration validation.
func SampleReceiverSecrets(r Receiver) (Receiver, error) {
	return ResolveReceiverSecrets(r, func(field, value string) (string, error) {
		if !strings.Contains(value, "${") {
			return value, nil
		}
		sample, err := secret.Expand(value, func(string) (string, error) {
			switch field {
			case "url":
				if isSingleSecretReference(value) {
					return "https://example.org/webhook", nil
				}
			case "signing_key":
				return strings.Repeat("a", sampleSigningKeyLength), nil
			}
			return "secret-value", nil
		})
		if err != nil {
			return "", InvalidField(field, "Use valid ${name} references.")
		}
		return sample, nil
	})
}

// ReceiverSecretNames extracts unique dependency names without reading credential values.
func ReceiverSecretNames(r Receiver) (map[string]struct{}, error) {
	names := make(map[string]struct{})
	_, err := ResolveReceiverSecrets(r, func(field, value string) (string, error) {
		result, err := secret.Expand(value, func(name string) (string, error) { names[name] = struct{}{}; return "", nil })
		if err != nil {
			return "", InvalidField(field, "Use valid ${name} references.")
		}
		return result, nil
	})
	return names, err
}

// isSingleSecretReference recognizes a whole-field secret reference for sample URL substitution.
func isSingleSecretReference(value string) bool {
	return strings.HasPrefix(value, "${") && strings.Count(value, "${") == 1 && strings.HasSuffix(value, "}")
}
