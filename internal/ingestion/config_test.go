package ingestion

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDefaultConfig(t *testing.T) {
	t.Parallel()
	config := DefaultConfig()
	require.Equal(t, Config{
		Size:      64,
		Delay:     2 * time.Millisecond,
		Workers:   2,
		QueueSize: 4096,
	}, config)
	require.NoError(t, config.Validate())
	config.Size = 0
	require.NoError(t, config.Validate())
}
