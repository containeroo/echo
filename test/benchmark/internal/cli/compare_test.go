package cli

import (
	"testing"

	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/require"
)

func TestParseCompare(t *testing.T) {
	t.Parallel()
	t.Run("report paths", func(t *testing.T) {
		t.Parallel()
		config, err := ParseCompare([]string{"--baseline=before.json", "--candidate=after.json"}, "dev")
		require.NoError(t, err)
		require.Equal(t, CompareConfig{Baseline: "before.json", Candidate: "after.json"}, config)
	})
	t.Run("required paths", func(t *testing.T) {
		t.Parallel()
		_, err := ParseCompare(nil, "dev")
		require.Error(t, err)
	})
	t.Run("help", func(t *testing.T) {
		t.Parallel()
		_, err := ParseCompare([]string{"--help"}, "dev")
		require.True(t, tinyflags.IsHelpRequested(err))
	})
}
