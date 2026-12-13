package compare

import (
	"bytes"
	"strings"
	"testing"

	benchreport "github.com/containeroo/echo/test/benchmark/internal/report"
)

func TestSignalStorageComparison(t *testing.T) {
	t.Parallel()
	baseline := verifiedFixture(100)
	baseline.Postgres = &benchreport.PostgresDiagnostics{Tables: map[string]benchreport.PostgresTableDiagnostics{
		"public.signals": {
			Counters: map[string]float64{"n_tup_upd": 100},
			Before:   benchreport.TableSnapshot{IndexBytes: 1000, TotalBytes: 2000},
			After:    benchreport.TableSnapshot{IndexBytes: 2000, TotalBytes: 4000, DeadTuples: 80},
		},
	}}
	candidate := verifiedFixture(200)
	candidate.Postgres = &benchreport.PostgresDiagnostics{Tables: map[string]benchreport.PostgresTableDiagnostics{
		"public.signals": {
			Before: benchreport.TableSnapshot{IndexBytes: 1000, TotalBytes: 2000},
			After:  benchreport.TableSnapshot{IndexBytes: 1000, TotalBytes: 2000},
		},
		"public.signal_state": {
			Counters: map[string]float64{"n_tup_upd": 200},
			Before:   benchreport.TableSnapshot{IndexBytes: 500, TotalBytes: 1000},
			After:    benchreport.TableSnapshot{IndexBytes: 1500, TotalBytes: 3000, DeadTuples: 40},
		},
	}}
	var output bytes.Buffer
	compareSignalStorage(&output, baseline, candidate)
	for _, line := range strings.Split(output.String(), "\n") {
		if strings.HasPrefix(line, "signal storage index growth bytes/ping") {
			fields := strings.Fields(line)
			if strings.Join(fields[len(fields)-3:], " ") != "10.000 5.000 -50.0%" {
				t.Fatal(line)
			}
			return
		}
	}
	t.Fatal(output.String())
}
