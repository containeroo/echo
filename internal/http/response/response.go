// Package response writes the JSON responses consumed by HTTP clients.
package response

import (
	"net/http"

	kit "github.com/containeroo/httpkit/response"
)

// problemResponse represents an HTTP error and its field-specific validation messages.
type problemResponse struct {
	// Error is the safe message displayed to API clients.
	Error string `json:"error"`
	// Problems maps invalid input names to corrective messages.
	Problems map[string]string `json:"problems"`
}

// Problem writes a public error message and its optional field-specific explanations.
func Problem(w http.ResponseWriter, status int, message string, fields map[string]string) {
	if fields == nil {
		fields = map[string]string{}
	}

	kit.WriteJSON(w, status, problemResponse{Error: message, Problems: fields})
}
