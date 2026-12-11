package secret

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnvironmentPolicyValidate(t *testing.T) {
	t.Parallel()

	t.Run("accepts conventional environment names", func(t *testing.T) {
		t.Parallel()

		assert.NoError(t, environmentPolicy.Validate("SLACK_TOKEN"))
		assert.NoError(t, environmentPolicy.Validate("smtpPassword"))
		assert.NoError(t, environmentPolicy.Validate("_TOKEN_1"))
		assert.NoError(t, environmentPolicy.Validate("ECHO__SECRET_WEBHOOK_TOKEN"))
		assert.NoError(t, environmentPolicy.Validate("ECHO__SECRET__WEBHOOK_TOKEN"))
		assert.NoError(t, environmentPolicy.Validate("ECHO__SECRET___WEBHOOK_TOKEN"))
		assert.NoError(t, environmentPolicy.Validate("ECHO__SECRET_ABC"))
		assert.NoError(t, environmentPolicy.Validate("ECHO__SECRET__"))
		assert.NoError(t, environmentPolicy.Validate("echo__secret_token"))
	})

	t.Run("rejects malformed names", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, environmentPolicy.Validate(""), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("1TOKEN"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("TOKEN NAME"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("TOKEN-NAME"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("TOKEN=value"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("${TOKEN}"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("env:TOKEN"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("TÖKEN"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("TOKEN\x00"), ErrInvalid)
	})

	t.Run("protects application configuration including future flags", func(t *testing.T) {
		t.Parallel()

		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__DATABASE_URL"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__RECEIVER_ENCRYPTION_KEY"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__OIDC_CLIENT_SECRET"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__SETUP_TOKEN"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__FUTURE_FLAG"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("echo__database_url"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__SECRET_"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__SECRET"), ErrInvalid)
	})

	t.Run("protects system variables regardless of case", func(t *testing.T) {
		t.Parallel()

		for _, name := range environmentPolicy.ReservedNames {
			assert.ErrorIs(t, environmentPolicy.Validate(name), ErrInvalid, name)
		}
		assert.ErrorIs(t, environmentPolicy.Validate("Path"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("home"), ErrInvalid)
		assert.NoError(t, environmentPolicy.Validate("HOME_TOKEN"))
	})
}

func TestEnvironmentBindingPolicy(t *testing.T) {
	t.Parallel()

	t.Run("returned policy cannot mutate enforcement", func(t *testing.T) {
		t.Parallel()

		policy := EnvironmentBindingPolicy()
		policy.ReservedNames[0] = "CUSTOM_TOKEN"
		policy.ReservedPrefixes[0] = "OTHER__"
		policy.AllowedPrefixes[0] = "OTHER__SECRET__"

		assert.ErrorIs(t, environmentPolicy.Validate("PATH"), ErrInvalid)
		assert.ErrorIs(t, environmentPolicy.Validate("ECHO__DATABASE_URL"), ErrInvalid)
		assert.NoError(t, environmentPolicy.Validate("ECHO__SECRET__TOKEN"))
		assert.NoError(t, environmentPolicy.Validate("CUSTOM_TOKEN"))
	})

	t.Run("namespace message follows policy", func(t *testing.T) {
		t.Parallel()

		policy := EnvironmentBindingPolicy()
		assert.Equal(t, "Environment variables starting with ECHO__ are reserved for application configuration. Use ECHO__SECRET_ or a variable outside the reserved namespace.", policy.ReservedPrefixMessage)

		policy.ReservedPrefixes = []string{"APP_"}
		policy.AllowedPrefixes = []string{"APP_TOKEN_"}
		assert.Contains(t, policy.reservedPrefixMessage(), "starting with APP_")
		assert.Contains(t, policy.reservedPrefixMessage(), "Use APP_TOKEN_")
	})

	t.Run("length and character restrictions follow policy", func(t *testing.T) {
		t.Parallel()

		policy := EnvironmentBindingPolicy()
		assert.NoError(t, policy.Validate(strings.Repeat("A", policy.MaxLength)))
		assert.ErrorIs(t, policy.Validate(strings.Repeat("A", policy.MaxLength+1)), ErrInvalid)

		policy.InitialCharacters = "X"
		policy.Characters = "X1"
		policy.MaxLength = 2

		assert.NoError(t, policy.Validate("X1"))
		assert.ErrorIs(t, policy.Validate("A1"), ErrInvalid)
		assert.ErrorIs(t, policy.Validate("XX1"), ErrInvalid)
		assert.ErrorIs(t, policy.Validate("XA"), ErrInvalid)
	})
}
