package endpoint

import "github.com/containeroo/echo/internal/secret"

// secretResponse contains non-sensitive secret metadata.
type secretResponse struct {
	// Managed indicates that deployment YAML controls the resource.
	Managed bool `json:"managed,omitempty"`
	// Name is the immutable reference name.
	Name string `json:"name"`
	// Source identifies the credential provider.
	Source secret.Source `json:"source"`
	// UsedBy counts referencing receivers.
	UsedBy int64 `json:"used_by"`
}

// secretView contains only non-sensitive credential metadata.
func secretView(s secret.Entry) secretResponse {
	return secretResponse{
		Managed: s.Managed,
		Name:    s.Name,
		Source:  s.Source,
		UsedBy:  s.UsedBy,
	}
}

// secretViews projects metadata for both browser and REST clients, including an empty JSON array.
func secretViews(entries []secret.Entry) []secretResponse {
	out := make([]secretResponse, 0, len(entries))
	for _, entry := range entries {
		out = append(out, secretView(entry))
	}
	return out
}
