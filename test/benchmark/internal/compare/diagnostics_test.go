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
	candidate.Extended = &benchreport.ExtendedDiagnostics{
		Interval: time.Second,
		CPU:      benchreport.CPUUsage{ElapsedSeconds: 1, UsageMicros: 500000},
	}
	var output bytes.Buffer

	if err := Compare(&output, baseline, candidate); err != nil || !strings.Contains(output.String(), "Extended diagnostic settings differ") {
		t.Fatalf("expected diagnostic warning: %s, %v", output.String(), err)
	}

	baseline.Extended = &benchreport.ExtendedDiagnostics{
		Interval: time.Second,
		CPU:      benchreport.CPUUsage{ElapsedSeconds: 1, UsageMicros: 1000000},
	}
	output.Reset()

	if err := Compare(&output, baseline, candidate); err != nil || !strings.Contains(output.String(), "PostgreSQL CPU milliseconds/ping") || strings.Contains(output.String(), "Extended diagnostic settings differ") {
		t.Fatalf("expected integrated CPU comparison: %s, %v", output.String(), err)
	}
}

func TestNewFallbackCounterComparison(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	candidate := baseline
	key := `echo_ingestion_fallback_reasons_total{reason="target_unavailable"}`
	candidate.Counters = map[string]float64{key: candidate.ElapsedSeconds * 3}
	var output bytes.Buffer

	if err := Compare(&output, baseline, candidate); err != nil {
		t.Fatal(err)
	}

	for line := range strings.SplitSeq(output.String(), "\n") {
		if strings.HasPrefix(line, key) {
			fields := strings.Fields(line)
			if len(fields) != 5 || fields[2] != "n/a" || fields[3] != "3.000" || fields[4] != "n/a" {
				t.Fatalf("unexpected reason comparison: %s", line)
			}
			return
		}
	}
	t.Fatalf("missing candidate-only reason: %s", output.String())
}
