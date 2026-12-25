package response

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
)

// MaxJSONBodySize bounds JSON request bodies.
const MaxJSONBodySize = 256 * 1024

// ErrorResponse contains a safe error message.
type ErrorResponse struct {
	// Error describes the failure.
	Error string `json:"error"`
}

// JSON writes a JSON response without exposing sensitive request data.
func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// DecodeJSON accepts a single bounded JSON document with known fields only.
func DecodeJSON[T any](w http.ResponseWriter, r *http.Request, value *T, limit int64) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		Problem(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json.", nil)
		return false
	}

	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	// Decode through a pointer so JSON null cannot masquerade as a zero-valued request.
	var decoded *T
	if err := decoder.Decode(&decoded); err != nil || decoded == nil {
		Problem(w, http.StatusBadRequest, "Invalid JSON request.", nil)
		return false
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		Problem(w, http.StatusBadRequest, "Expected one JSON document.", nil)
		return false
	}

	*value = *decoded
	return true
}
