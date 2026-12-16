package compare

import (
	"context"
	"testing"

	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/require"
)

func TestParseCompare(t *testing.T) {
	t.Parallel()
	t.Run("report paths", func(t *testing.T) {
		t.Parallel()

		config, err := parseConfig([]string{"--baseline=before.json", "--candidate=after.json"}, "dev")
		require.NoError(t, err)
		require.Equal(t, options{Baseline: "before.json", Candidate: "after.json"}, config)
	})
	t.Run("required paths", func(t *testing.T) {
		t.Parallel()

		_, err := parseConfig(nil, "dev")
		require.Error(t, err)
	})
	t.Run("help", func(t *testing.T) {
		t.Parallel()

		_, err := parseConfig([]string{"--help"}, "dev")
		require.True(t, tinyflags.IsHelpRequested(err))
	})
}

// parseConfig parses the registered comparison command without opening reports.
func parseConfig(args []string, version string) (options, error) {
	root := tinyflags.NewCommand("echo-benchmark", tinyflags.ContinueOnError).RequireCommand()
	root.Version(version)
	root.EnvPrefix("ECHO_BENCHMARK_")
	command := root.Command("compare", "Compare reports")
	config := registerFlags(command)
	command.Run(func(context.Context) error { return nil })

	if _, err := root.ParseRunner(append([]string{"compare"}, args...)); err != nil {
		return options{}, err
	}

	return *config, nil
}

func TestEnvironmentFlags(t *testing.T) {
	t.Setenv("ECHO_BENCHMARK_COMPARE__BASELINE", "before.json")
	t.Setenv("ECHO_BENCHMARK_COMPARE__CANDIDATE", "after.json")

	config, err := parseConfig(nil, "dev")
	require.NoError(t, err)
	require.Equal(t, options{Baseline: "before.json", Candidate: "after.json"}, config)
}
