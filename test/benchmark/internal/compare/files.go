package compare

import (
	"fmt"
	"io"

	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// Files loads two verified reports and compares their measurements.
func Files(output io.Writer, baselineFile, candidateFile string) error {
	baseline, err := report.Read(baselineFile)
	if err != nil {
		return fmt.Errorf("baseline: %w", err)
	}

	candidate, err := report.Read(candidateFile)
	if err != nil {
		return fmt.Errorf("candidate: %w", err)
	}

	return Compare(output, baseline, candidate)
}
