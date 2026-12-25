package frontend

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPingSnippets(t *testing.T) {
	t.Parallel()

	const url = "https://echo.example.org/prefix/ping/backup"

	t.Run("secure", func(t *testing.T) {
		t.Parallel()

		examples := pingSnippets(url, true)
		require.Len(t, examples, 5)

		for _, example := range examples {
			require.Contains(t, example.URL, url)
			require.Contains(t, example.URL, "ECHO_PING_TOKEN")
		}
	})

	t.Run("public", func(t *testing.T) {
		t.Parallel()

		examples := pingSnippets(url, false)
		require.Len(t, examples, 5)

		for _, example := range examples {
			require.Contains(t, example.URL, url)
			require.NotContains(t, example.URL, "TOKEN")
		}
	})

	t.Run("integration order", func(t *testing.T) {
		t.Parallel()

		examples := pingSnippets(url, false)
		require.Len(t, examples, 5)

		require.Equal(t, "curl", examples[0].Label)
		require.Equal(t, "echoctl", examples[1].Label)
		require.Equal(t, "Python", examples[2].Label)
		require.Equal(t, "systemd · ExecStartPost", examples[3].Label)
		require.Equal(t, "Kubernetes · container command", examples[4].Label)
	})
}

func TestCurlSnippet(t *testing.T) {
	t.Parallel()

	const url = "https://echo.example.org/ping/backup"

	t.Run("public", func(t *testing.T) {
		t.Parallel()

		expected := `curl -fsS --max-time 15 -- 'https://echo.example.org/ping/backup'`

		require.Equal(t, expected, curlSnippet(url, false))
	})

	t.Run("secure", func(t *testing.T) {
		t.Parallel()

		expected := `curl -fsS --max-time 15 -H "Authorization: Bearer ${ECHO_PING_TOKEN:?}" -- 'https://echo.example.org/ping/backup'`

		require.Equal(t, expected, curlSnippet(url, true))
	})

	t.Run("escaped URL", func(t *testing.T) {
		t.Parallel()

		expected := `curl -fsS --max-time 15 -- 'https://echo.example.org/ping/backup'"'"'test'`

		require.Equal(t, expected, curlSnippet(url+"'test", false))
	})
}

func TestEchoctlSnippet(t *testing.T) {
	t.Parallel()

	const url = "https://echo.example.org/ping/backup"

	t.Run("public", func(t *testing.T) {
		t.Parallel()

		expected := `ECHOCTL__PING_URL='https://echo.example.org/ping/backup' echoctl ping`

		require.Equal(t, expected, echoctlSnippet(url, false))
	})

	t.Run("secure", func(t *testing.T) {
		t.Parallel()

		expected := `ECHOCTL__PING_URL='https://echo.example.org/ping/backup' ECHOCTL__PING_TOKEN="${ECHO_PING_TOKEN:?}" echoctl ping`

		require.Equal(t, expected, echoctlSnippet(url, true))
	})

	t.Run("escaped URL", func(t *testing.T) {
		t.Parallel()

		expected := `ECHOCTL__PING_URL='https://echo.example.org/ping/backup'"'"'test' echoctl ping`

		require.Equal(t, expected, echoctlSnippet(url+"'test", false))
	})
}

func TestPythonSnippet(t *testing.T) {
	t.Parallel()

	const url = "https://echo.example.org/ping/backup"

	t.Run("public", func(t *testing.T) {
		t.Parallel()

		expected := `import urllib.request

request = urllib.request.Request("https://echo.example.org/ping/backup")
with urllib.request.urlopen(request, timeout=15):
    pass`

		require.Equal(t, expected, pythonSnippet(url, false))
	})

	t.Run("secure", func(t *testing.T) {
		t.Parallel()

		expected := `import urllib.request
import os

request = urllib.request.Request("https://echo.example.org/ping/backup", headers={"Authorization": "Bearer " + os.environ["ECHO_PING_TOKEN"]})
with urllib.request.urlopen(request, timeout=15):
    pass`

		require.Equal(t, expected, pythonSnippet(url, true))
	})

	t.Run("escaped URL", func(t *testing.T) {
		t.Parallel()

		expected := `import urllib.request

request = urllib.request.Request("https://echo.example.org/ping/backup\"test")
with urllib.request.urlopen(request, timeout=15):
    pass`

		require.Equal(t, expected, pythonSnippet(url+`"test`, false))
	})
}

func TestSystemdSnippet(t *testing.T) {
	t.Parallel()

	t.Run("public", func(t *testing.T) {
		t.Parallel()

		command := `curl -fsS --max-time 15 -- 'https://echo.example.org/ping/backup'`
		expected := `ExecStartPost=/bin/sh -c "curl -fsS --max-time 15 -- 'https://echo.example.org/ping/backup'"`

		require.Equal(t, expected, systemdSnippet(command))
	})

	t.Run("secure", func(t *testing.T) {
		t.Parallel()

		command := `curl -H "Authorization: Bearer ${ECHO_PING_TOKEN:?}"`
		expected := `ExecStartPost=/bin/sh -c "curl -H \"Authorization: Bearer $${ECHO_PING_TOKEN:?}\""`

		require.Equal(t, expected, systemdSnippet(command))
	})

	t.Run("percent escaping", func(t *testing.T) {
		t.Parallel()

		command := `curl 'https://echo.example.org/ping/backup%20job'`
		expected := `ExecStartPost=/bin/sh -c "curl 'https://echo.example.org/ping/backup%%20job'"`

		require.Equal(t, expected, systemdSnippet(command))
	})

	t.Run("dollar escaping", func(t *testing.T) {
		t.Parallel()

		command := `echo "$VALUE"`
		expected := `ExecStartPost=/bin/sh -c "echo \"$$VALUE\""`

		require.Equal(t, expected, systemdSnippet(command))
	})
}

func TestKubernetesSnippet(t *testing.T) {
	t.Parallel()

	t.Run("public", func(t *testing.T) {
		t.Parallel()

		command := `curl -fsS --max-time 15 -- 'https://echo.example.org/ping/backup'`
		expected := `command: ["/bin/sh", "-c", "curl -fsS --max-time 15 -- 'https://echo.example.org/ping/backup'"]`

		require.Equal(t, expected, kubernetesSnippet(command))
	})

	t.Run("secure", func(t *testing.T) {
		t.Parallel()

		command := `curl -H "Authorization: Bearer ${ECHO_PING_TOKEN:?}"`
		expected := `command: ["/bin/sh", "-c", "curl -H \"Authorization: Bearer ${ECHO_PING_TOKEN:?}\""]`

		require.Equal(t, expected, kubernetesSnippet(command))
	})

	t.Run("backslash escaping", func(t *testing.T) {
		t.Parallel()

		command := `echo "a\b"`
		expected := `command: ["/bin/sh", "-c", "echo \"a\\b\""]`

		require.Equal(t, expected, kubernetesSnippet(command))
	})
}

func TestShellQuote(t *testing.T) {
	t.Parallel()

	t.Run("empty", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `''`, shellQuote(""))
	})

	t.Run("plain text", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'hello'`, shellQuote("hello"))
	})

	t.Run("spaces", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'hello world'`, shellQuote("hello world"))
	})

	t.Run("single quote", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'hello'"'"'world'`, shellQuote("hello'world"))
	})

	t.Run("multiple single quotes", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'a'"'"'b'"'"'c'`, shellQuote("a'b'c"))
	})

	t.Run("double quotes", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'hello"world'`, shellQuote(`hello"world`))
	})

	t.Run("environment variable", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'$HOME'`, shellQuote("$HOME"))
	})

	t.Run("shell metacharacters", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'a; b && c | d'`, shellQuote("a; b && c | d"))
	})

	t.Run("command substitution", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'$(hostname)'`, shellQuote("$(hostname)"))
	})

	t.Run("backslash", func(t *testing.T) {
		t.Parallel()

		require.Equal(t, `'a\b'`, shellQuote(`a\b`))
	})
}

func TestAPISnippets(t *testing.T) {
	t.Parallel()

	examples := apiSnippets("https://echo.example.org/hb")
	require.Len(t, examples, 5)
	require.Contains(t, examples[0].URL, "https://echo.example.org/hb/api/v1/groups")
	require.Contains(t, examples[0].URL, "$ECHO_API_TOKEN")
	require.Contains(t, examples[1].URL, "echoctl export")
	require.Contains(t, examples[2].URL, `os.environ["ECHO_API_TOKEN"]`)
	require.Contains(t, examples[3].URL, "ExecStartPost=")
	require.Contains(t, examples[4].URL, "command:")
}
