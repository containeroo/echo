package protocol

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidMetricName(t *testing.T) {
	t.Parallel()

	t.Run("ASCII identifiers", func(t *testing.T) {
		t.Parallel()

		assert.True(t, ValidMetricName("_files2"))
		assert.True(t, ValidMetricName("Backup_01"))
		assert.False(t, ValidMetricName("2files"))
		assert.False(t, ValidMetricName("files-failed"))
		assert.False(t, ValidMetricName("grösse"))
	})

	t.Run("length boundaries", func(t *testing.T) {
		t.Parallel()

		assert.False(t, ValidMetricName(""))
		assert.True(t, ValidMetricName(strings.Repeat("a", MaxMetricName)))
		assert.False(t, ValidMetricName(strings.Repeat("a", MaxMetricName+1)))
	})
}
