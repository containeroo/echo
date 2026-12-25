package frontend

import (
	"strconv"
	"strings"
)

// pingSnippets builds success reports without embedding credentials in the page.
func pingSnippets(url string, secure bool) []copyURL {
	curl := curlSnippet(url, secure)

	return []copyURL{
		newCopyURL("curl", curl),
		newCopyURL("echoctl", echoctlSnippet(url, secure)),
		newCopyURL("Python", pythonSnippet(url, secure)),
		newCopyURL("systemd · ExecStartPost", systemdSnippet(curl)),
		newCopyURL("Kubernetes · container command", kubernetesSnippet(curl)),
	}
}

// curlSnippet builds a curl command for sending a success ping.
func curlSnippet(url string, secure bool) string {
	command := "curl -fsS --max-time 15"
	if secure {
		command += ` -H "Authorization: Bearer ${ECHO_PING_TOKEN:?}"`
	}

	return command + " -- " + shellQuote(url)
}

// echoctlSnippet builds an echoctl command for sending a success ping.
func echoctlSnippet(url string, secure bool) string {
	command := "ECHOCTL__PING_URL=" + shellQuote(url)
	if secure {
		command += ` ECHOCTL__PING_TOKEN="${ECHO_PING_TOKEN:?}"`
	}

	return command + " echoctl ping"
}

// pythonSnippet builds a Python script for sending a success ping.
func pythonSnippet(url string, secure bool) string {
	imports := "import urllib.request\n"
	headers := ""
	if secure {
		imports += "import os\n"
		headers = `, headers={"Authorization": "Bearer " + os.environ["ECHO_PING_TOKEN"]}`
	}

	return imports + "\n" +
		"request = urllib.request.Request(" + strconv.Quote(url) + headers + ")\n" +
		"with urllib.request.urlopen(request, timeout=15):\n" +
		"    pass"
}

// systemdSnippet wraps a curl command in a systemd ExecStartPost directive.
func systemdSnippet(command string) string {
	escaped := strings.NewReplacer("%", "%%", "$", "$$").Replace(command)

	return "ExecStartPost=/bin/sh -c " + strconv.Quote(escaped)
}

// kubernetesSnippet wraps a curl command in a Kubernetes container command.
func kubernetesSnippet(command string) string {
	return `command: ["/bin/sh", "-c", ` + strconv.Quote(command) + "]"
}

// shellQuote escapes a value for use as a single shell argument.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// apiSnippets builds authenticated read-only API examples without embedding credentials.
func apiSnippets(base string) []copyURL {
	url := strings.TrimRight(base, "/") + "/api/v1/groups"
	curl := `curl -fsS --max-time 15 -H "Authorization: Bearer $ECHO_API_TOKEN" -- ` + shellQuote(url)
	cli := "ECHOCTL__API_URL=" + shellQuote(base) + ` ECHOCTL__API_TOKEN="${ECHO_API_TOKEN:?}" echoctl export`
	python := "import os\nimport urllib.request\n\n" +
		"request = urllib.request.Request(" + strconv.Quote(url) + `, headers={"Authorization": "Bearer " + os.environ["ECHO_API_TOKEN"]})` + "\n" +
		"with urllib.request.urlopen(request, timeout=15) as response:\n    print(response.read().decode())"

	return []copyURL{
		newCopyURL("curl", curl),
		newCopyURL("echoctl", cli),
		newCopyURL("Python", python),
		newCopyURL("systemd · ExecStartPost", systemdSnippet(curl)),
		newCopyURL("Kubernetes · container command", kubernetesSnippet(curl)),
	}
}
