package compare

import (
	"bytes"
	"strings"
	"testing"
	"time"

	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

func TestExtendedDiagnosticsComparison(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	candidate := baseline
	candidate.Extended = &benchreport.ExtendedDiagnostics{Interval: time.Second, CPU: benchreport.CPUUsage{ElapsedSeconds: 1, UsageMicros: 500000}}
	var output bytes.Buffer
	if err := Compare(&output, baseline, candidate); err != nil || !strings.Contains(output.String(), "Extended diagnostic settings differ") {
		t.Fatalf("expected diagnostic warning: %s, %v", output.String(), err)
	}
	baseline.Extended = &benchreport.ExtendedDiagnostics{Interval: time.Second, CPU: benchreport.CPUUsage{ElapsedSeconds: 1, UsageMicros: 1000000}}
	output.Reset()
	if err := Compare(&output, baseline, candidate); err != nil || !strings.Contains(output.String(), "PostgreSQL CPU milliseconds/ping") || strings.Contains(output.String(), "Extended diagnostic settings differ") {
		t.Fatalf("expected integrated CPU comparison: %s, %v", output.String(), err)
	}
}
