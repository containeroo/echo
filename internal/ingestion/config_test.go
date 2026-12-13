package ingestion

import (
	"os/exec"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBenchmarkIngestionBoundsMatchConfig(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		size, workers, queue int
	}{
		{"maximum batch", MaxBatchSize, 1, MaxBatchSize},
		{"batch above maximum", MaxBatchSize + 1, 1, MaxBatchSize + 1},
		{"maximum workers", 1, MaxWorkers, 1},
		{"workers above maximum", 1, MaxWorkers + 1, 1},
		{"maximum queue", 1, 1, MaxQueueSize},
		{"queue above maximum", 1, 1, MaxQueueSize + 1},
		{"queue below batch", 2, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := DefaultConfig()
			config.Size, config.Workers, config.QueueSize = tc.size, tc.workers, tc.queue
			cmd := exec.Command("sh", "-c", `. ../../test/benchmark/scripts/config.sh
				ingestion_batch_size=$1 ingestion_workers=$2 ingestion_queue_size=$3
				validate_ingestion`, "sh", strconv.Itoa(tc.size), strconv.Itoa(tc.workers), strconv.Itoa(tc.queue))
			err := cmd.Run()
			if config.Validate() == nil {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
