package secret

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpand(t *testing.T) {
	t.Parallel()

	t.Run("plain values stay literal", func(t *testing.T) {
		t.Parallel()

		value, err := Expand("Bearer ordinary-token", func(string) (string, error) {
			return "", ErrUnavailable
		})
		require.NoError(t, err)
		assert.Equal(t, "Bearer ordinary-token", value)
	})

	t.Run("interpolates repeated references", func(t *testing.T) {
		t.Parallel()

		value, err := Expand("Bearer ${token}-${token}", func(name string) (string, error) {
			assert.Equal(t, "token", name)
			return "abc", nil
		})
		require.NoError(t, err)
		assert.Equal(t, "Bearer abc-abc", value)
	})

	t.Run("does not recursively expand secret values", func(t *testing.T) {
		t.Parallel()

		value, err := Expand("${one}", func(name string) (string, error) {
			assert.Equal(t, "one", name)
			return "${second-secret}", nil
		})
		require.NoError(t, err)
		assert.Equal(t, "${second-secret}", value)
	})

	t.Run("rejects legacy prefixed references", func(t *testing.T) {
		t.Parallel()

		_, err := Expand("${secret:token}", func(string) (string, error) {
			t.Fatal("unexpected lookup")
			return "", nil
		})
		require.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("supports multiple distinct names", func(t *testing.T) {
		t.Parallel()

		value, err := Expand("${first_key}/${second-key}", func(name string) (string, error) {
			return name, nil
		})
		require.NoError(t, err)
		assert.Equal(t, "first_key/second-key", value)
	})

	t.Run("rejects arbitrary environment references", func(t *testing.T) {
		t.Parallel()

		_, err := Expand("${env:ECHO__DATABASE_URL}", func(string) (string, error) {
			assert.Fail(t, "unexpected lookup")
			return "", nil
		})
		require.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("rejects arbitrary file references", func(t *testing.T) {
		t.Parallel()

		_, err := Expand("${file:/etc/passwd}", func(string) (string, error) {
			return "", ErrUnavailable
		})
		require.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("rejects malformed references", func(t *testing.T) {
		t.Parallel()

		_, err := Expand("${token", func(string) (string, error) {
			return "", ErrUnavailable
		})
		require.ErrorIs(t, err, ErrInvalid)
	})

	t.Run("fails closed for missing credentials", func(t *testing.T) {
		t.Parallel()

		value, err := Expand("Bearer ${missing}", func(string) (string, error) {
			return "", ErrUnavailable
		})
		require.ErrorIs(t, err, ErrUnavailable)
		assert.Empty(t, value)
	})

	t.Run("rejects an oversized literal suffix after expansion", func(t *testing.T) {
		t.Parallel()

		value, err := Expand("${token}"+strings.Repeat("x", MaxValueSize), func(string) (string, error) {
			return "a", nil
		})
		require.ErrorIs(t, err, ErrInvalid)
		assert.Empty(t, value)
	})

	t.Run("accepts an expansion at the exact size limit", func(t *testing.T) {
		t.Parallel()

		value, err := Expand("${token}"+strings.Repeat("x", MaxValueSize-1), func(string) (string, error) {
			return "a", nil
		})
		require.NoError(t, err)
		assert.Len(t, value, MaxValueSize)
	})

	t.Run("rejects oversized expansion", func(t *testing.T) {
		t.Parallel()

		_, err := Expand("Bearer ${large}", func(string) (string, error) {
			return strings.Repeat("x", MaxValueSize), nil
		})
		require.ErrorIs(t, err, ErrInvalid)
	})
}

func TestRead(t *testing.T) {
	t.Parallel()

	t.Run("encrypted credential remains literal", func(t *testing.T) {
		t.Parallel()

		value, err := Read(Encrypted, " ${env:HOME} ")
		require.NoError(t, err)
		assert.Equal(t, " ${env:HOME} ", value)
	})

	t.Run("reserved environment variables are rejected", func(t *testing.T) {
		t.Parallel()

		_, err := Read(Environment, "HOME")
		require.ErrorIs(t, err, ErrUnavailable)

		_, err = Read(Environment, "ECHO__RECEIVER_ENCRYPTION_KEY")
		require.ErrorIs(t, err, ErrUnavailable)
	})

	t.Run("resolves provisioned environment variable", func(t *testing.T) {
		t.Parallel()

		name := fmt.Sprintf("WEBHOOK_TEST_%d", time.Now().UnixNano())
		require.NoError(t, os.Setenv(name, "test-credential"))

		t.Cleanup(func() {
			require.NoError(t, os.Unsetenv(name))
		})
		value, err := Read(Environment, name)
		require.NoError(t, err)
		assert.Equal(t, "test-credential", value)
	})

	t.Run("missing environment variable fails without revealing its name", func(t *testing.T) {
		t.Parallel()

		name := fmt.Sprintf("WEBHOOK_MISSING_%d", time.Now().UnixNano())
		_, err := Read(Environment, name)
		require.ErrorIs(t, err, ErrUnavailable)
		assert.NotContains(t, err.Error(), name)
	})

}

func TestReadEnvironment(t *testing.T) {
	t.Run("looks up the exact binding name", func(t *testing.T) {
		t.Setenv("echoTestWebhookToken", "ordinary-credential")
		t.Setenv("ECHO__SECRET_TEST_WEBHOOK_TOKEN", "single-underscore-credential")
		t.Setenv("ECHO__SECRET__TEST_WEBHOOK_TOKEN", "namespaced-credential")

		value, err := Read(Environment, "echoTestWebhookToken")
		require.NoError(t, err)
		assert.Equal(t, "ordinary-credential", value)

		value, err = Read(Environment, "ECHO__SECRET_TEST_WEBHOOK_TOKEN")
		require.NoError(t, err)
		assert.Equal(t, "single-underscore-credential", value)

		value, err = Read(Environment, "ECHO__SECRET__TEST_WEBHOOK_TOKEN")
		require.NoError(t, err)
		assert.Equal(t, "namespaced-credential", value)
	})

	t.Run("rejects existing protected values without disclosure", func(t *testing.T) {
		t.Setenv("ECHO__DATABASE_URL", "private-database-url")
		t.Setenv("ECHO__SECRET_", "private-invalid-binding")

		value, err := Read(Environment, "ECHO__DATABASE_URL")
		require.ErrorIs(t, err, ErrUnavailable)
		assert.Empty(t, value)

		value, err = Read(Environment, "ECHO__SECRET_")
		require.ErrorIs(t, err, ErrUnavailable)
		assert.Empty(t, value)
	})
}

func TestReadSecretFile(t *testing.T) {
	t.Parallel()

	t.Run("preserves whitespace other than trailing line endings", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeErr := os.WriteFile(filepath.Join(dir, "token"), []byte(" secret \r\n"), 0600)
		require.NoError(t, writeErr)

		value, err := readSecretFile(dir, "token")
		require.NoError(t, err)
		assert.Equal(t, " secret ", value)
	})

	t.Run("follows Kubernetes style internal symlinks", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(dir, "..data"), 0700))

		writeErr := os.WriteFile(filepath.Join(dir, "..data", "token"), []byte("mounted-token"), 0600)
		require.NoError(t, writeErr)
		require.NoError(t, os.Symlink("..data/token", filepath.Join(dir, "token")))

		value, err := readSecretFile(dir, "token")
		require.NoError(t, err)
		assert.Equal(t, "mounted-token", value)
	})

	t.Run("rejects symlinks escaping the mount", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "token")
		require.NoError(t, os.WriteFile(outside, []byte("outside"), 0600))
		require.NoError(t, os.Symlink(outside, filepath.Join(dir, "token")))

		_, err := readSecretFile(dir, "token")
		require.ErrorIs(t, err, ErrUnavailable)
	})

	t.Run("rejects oversized files", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writeErr := os.WriteFile(
			filepath.Join(dir, "token"),
			[]byte(strings.Repeat("a", MaxValueSize+1)),
			0600,
		)
		require.NoError(t, writeErr)

		_, err := readSecretFile(dir, "token")
		require.ErrorIs(t, err, ErrUnavailable)
	})
}
