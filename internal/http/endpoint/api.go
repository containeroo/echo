package endpoint

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/accounts"
	"github.com/containeroo/echo/internal/apitoken"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/http/response"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// maxAPIRequestBodySize bounds JSON request bodies.
const maxAPIRequestBodySize = 256 * 1024

// apiOperations exposes only the signal and receiver capabilities allowed by REST.
type apiOperations interface {
	signal.SignalQueries
	signal.ReceiverQueries
	signal.SignalMutations
	signal.ReceiverMutations
}

// apiSecrets exposes metadata and mutations but cannot reveal credential values.
type apiSecrets interface {
	secret.MetadataReader
	secret.Mutations
}

// API holds the existing services used by machine-readable resource endpoints.
type API struct {
	// Groups manages organizational resource boundaries.
	Groups group.Repository
	// Signals validates and persists signals and receivers.
	Signals apiOperations
	// Secrets manages scoped credential metadata and mutations.
	Secrets apiSecrets
	// Accounts provides read-only instance directory access.
	Accounts *accounts.Service
	// Logger records safe mutation outcomes.
	Logger *slog.Logger
}

// idResponse returns an immutable resource identifier.
type idResponse struct {
	// ID identifies the saved resource.
	ID string `json:"id"`
}

// errorResponse contains a safe error message.
type errorResponse struct {
	// Error describes the failure.
	Error string `json:"error"`
}

// apiJSON writes a JSON response without exposing sensitive request data.
func apiJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// apiDecode accepts a single bounded JSON document with known fields only.
func apiDecode[T any](w http.ResponseWriter, r *http.Request, value *T) bool {
	return apiDecodeLimit(w, r, value, maxAPIRequestBodySize)
}

// apiDecodeLimit accepts a bounded JSON document using the resource-specific limit.
func apiDecodeLimit[T any](w http.ResponseWriter, r *http.Request, value *T, limit int64) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		response.Problem(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json.", nil)
		return false
	}

	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	// Decode through a pointer so JSON null cannot masquerade as a zero-valued request.
	var decoded *T
	if err := decoder.Decode(&decoded); err != nil || decoded == nil {
		response.Problem(w, http.StatusBadRequest, "Invalid JSON request.", nil)
		return false
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		response.Problem(w, http.StatusBadRequest, "Expected one JSON document.", nil)
		return false
	}

	*value = *decoded
	return true
}

// apiError maps domain failures without exposing receiver settings, credentials or database errors.
func (a API) apiError(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, group.ErrManaged):
		response.Problem(w, http.StatusForbidden, "Resource is managed by configuration.", nil)
	case errors.Is(err, group.ErrForbidden), errors.Is(err, appkitauth.ErrForbidden):
		response.Problem(w, http.StatusForbidden, "Access denied.", nil)
	case errors.Is(err, signal.ErrUnknown), errors.Is(err, group.ErrNotFound), errors.Is(err, secret.ErrUnavailable), errors.Is(err, apitoken.ErrNotFound):
		response.Problem(w, http.StatusNotFound, "Resource not found.", nil)
	case errors.Is(err, secret.ErrExists), errors.Is(err, secret.ErrInUse):
		response.Problem(w, http.StatusConflict, "Secret already exists or is in use.", nil)
	case errors.Is(err, signal.ErrInvalid), errors.Is(err, group.ErrInvalid), errors.Is(err, secret.ErrInvalid):
		response.Problem(w, http.StatusBadRequest, "Invalid resource configuration.", nil)
	default:
		a.Logger.ErrorContext(r.Context(), "API resource operation failed",
			"event", "api_resource_failed",
			"route", r.Pattern,
			"method", r.Method,
			"error_kind", security.ErrorKind(err),
		)
		response.Problem(w, http.StatusInternalServerError, "Resource operation unavailable.", nil)
	}
	return true
}

// audit records a successful mutation with public resource and principal identifiers only.
func (a API) audit(r *http.Request, id string) {
	p := apitoken.FromContext(r.Context())

	kind := string(p.Kind)
	if kind == "" {
		kind = "browser"
	}

	a.Logger.InfoContext(r.Context(), "API resource changed",
		"event", "api_resource_changed",
		"actor_type", kind,
		"token_id", p.TokenID,
		"username", p.Username,
		"group_id", group.FromContext(r.Context()).GroupID,
		"method", r.Method,
		"resource_id", id,
	)
}
