package contract

import "github.com/containeroo/echo/internal/secret"

// SecretResponse contains non-sensitive secret metadata.
type SecretResponse struct {
	// Managed indicates that deployment YAML controls the resource.
	Managed bool `json:"managed,omitempty"`
	// Name is the immutable reference name.
	Name string `json:"name"`
	// Source identifies the credential provider.
	Source secret.Source `json:"source"`
	// UsedBy counts referencing receivers.
	UsedBy int64 `json:"used_by"`
}

// SecretView contains only non-sensitive credential metadata.
func SecretView(s secret.Entry) SecretResponse {
	return SecretResponse{
		Managed: s.Managed,
		Name:    s.Name,
		Source:  s.Source,
		UsedBy:  s.UsedBy,
	}
}

// SecretViews projects metadata for both browser and REST clients, including an empty JSON array.
func SecretViews(entries []secret.Entry) []SecretResponse {
	out := make([]SecretResponse, 0, len(entries))

	for _, entry := range entries {
		out = append(out, SecretView(entry))
	}

	return out
}
