package source

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUntrackedDigest(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "untracked.txt")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0o600))

	before, err := untrackedDigest([]byte(path + "\x00"))
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(path, []byte("updated"), 0o600))

	after, err := untrackedDigest([]byte(path + "\x00"))
	require.NoError(t, err)

	assert.NotEqual(t, before, after)
}

func TestCompare(t *testing.T) {
	t.Parallel()

	before := State{
		components: map[string][32]byte{
			"tracked-diff": {1},
		},
	}

	t.Run("unchanged", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, Compare(before, before))
	})

	t.Run("changed", func(t *testing.T) {
		t.Parallel()

		after := State{
			components: map[string][32]byte{
				"tracked-diff": {2},
			},
		}

		require.ErrorContains(t, Compare(before, after), "checkout changed")
	})
}
