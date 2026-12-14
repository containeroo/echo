package protocol

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidRunID(t *testing.T) {
	t.Parallel()

	t.Run("accepts generated UUIDv7", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ValidRunID(NewRunID()))
	})

	t.Run("accepts canonical UUIDv4 from other clients", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ValidRunID("018f1234-5678-4000-8000-000000000001"))
	})

	t.Run("rejects uppercase and noncanonical forms", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ValidRunID("018F1234-5678-7000-8000-000000000001"))
		assert.False(t, ValidRunID("018f1234567870008000000000000001"))
		assert.False(t, ValidRunID("{018f1234-5678-7000-8000-000000000001}"))
	})

	t.Run("rejects malformed and empty identifiers", func(t *testing.T) {
		t.Parallel()
		assert.False(t, ValidRunID("not-a-uuid"))
		assert.False(t, ValidRunID(""))
		assert.False(t, ValidRunID("018g1234-5678-7000-8000-000000000001"))
	})
}

func TestValidatePingToken(t *testing.T) {
	t.Parallel()

	t.Run("accepts unsecured signals and valid token bounds", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, ValidatePingToken(""))
		assert.False(t, ValidToken(""))
		assert.True(t, ValidToken(strings.Repeat("a", MinTokenLength)))
		assert.True(t, ValidToken(strings.Repeat("a", MaxTokenLength)))
		require.NoError(t, ValidatePingToken(strings.Repeat("a", 32)))
		require.NoError(t, ValidatePingToken(strings.Repeat("aB_-", 64)))
	})

	t.Run("rejects invalid lengths and characters", func(t *testing.T) {
		t.Parallel()
		require.Error(t, ValidatePingToken(strings.Repeat("x", 31)))
		require.Error(t, ValidatePingToken(strings.Repeat("x", 257)))
		require.Error(t, ValidatePingToken(strings.Repeat("x", 31)+"/"))
		require.Error(t, ValidatePingToken(strings.Repeat("x", 31)+" "))
	})
}

func TestCleanMessage(t *testing.T) {
	t.Parallel()

	t.Run("removes invalid UTF-8 and control characters while preserving whitespace", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "first\n\tlast", CleanMessage(" \xfffirst\x00\n\tlast\x1b "))
	})

	t.Run("bounds the tail even when a multibyte character is split", func(t *testing.T) {
		t.Parallel()
		message := CleanMessage("é" + strings.Repeat("x", MaxMessageBytes-1))
		assert.Equal(t, strings.Repeat("x", MaxMessageBytes-1), message)
		require.NoError(t, ValidateMessage(message))
	})
}
