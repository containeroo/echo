package frontend

import (
	"errors"
	"fmt"
	"testing"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/http/auth"
	"github.com/stretchr/testify/assert"
)

func TestOIDCFailureMessage(t *testing.T) {
	t.Parallel()
	assert.Contains(t, oidcFailureMessage(fmt.Errorf("wrapped: %w", auth.ErrExternalAccountUnavailable)), "approve or link your account")
	assert.Equal(t, "OIDC sign-in failed. Please try again or contact your administrator.", oidcFailureMessage(appkitauth.ErrForbidden))
	assert.NotContains(t, oidcFailureMessage(errors.New("private provider detail")), "private provider detail")
}
