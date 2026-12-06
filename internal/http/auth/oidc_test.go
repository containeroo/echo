package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/containeroo/appkit/auth/oidc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBeginOIDC(t *testing.T) {
	t.Parallel()

	t.Run("discovery failure logged once without provider details", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		failure := errors.New("provider response containing private-token")
		service := &Service{
			logger: slog.New(slog.NewJSONHandler(&logs, nil)),
			discoverOIDC: func(context.Context) (*oidc.Flow, error) {
				return nil, failure
			},
		}

		err := service.BeginOIDC(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/login", nil))

		require.ErrorIs(t, err, failure)
		assert.Equal(t, 1, strings.Count(logs.String(), `"level":"ERROR"`))
		assert.Contains(t, logs.String(), `"reason":"provider_discovery_failed"`)
		assert.NotContains(t, logs.String(), "private-token")
	})
}

func TestCompleteOIDC(t *testing.T) {
	t.Parallel()

	t.Run("discovery failure logged once without provider details", func(t *testing.T) {
		t.Parallel()

		var logs bytes.Buffer
		failure := errors.New("provider response containing private-token")
		service := &Service{
			logger: slog.New(slog.NewJSONHandler(&logs, nil)),
			discoverOIDC: func(context.Context) (*oidc.Flow, error) {
				return nil, failure
			},
		}

		err := service.CompleteOIDC(
			httptest.NewRecorder(),
			httptest.NewRequest(
				http.MethodGet,
				"/auth/callback?code=private-code",
				nil,
			),
		)

		require.ErrorIs(t, err, failure)
		assert.Equal(t, 1, strings.Count(logs.String(), `"level":"ERROR"`))
		assert.Contains(t, logs.String(), `"reason":"provider_discovery_failed"`)
		assert.NotContains(t, logs.String(), "private-token")
		assert.NotContains(t, logs.String(), "private-code")
	})
}
