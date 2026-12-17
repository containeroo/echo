package suite

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/containeroo/echo/test/benchmark/internal/report"
)

// comparison keeps profiles in first-seen order so the first report defines the baseline.
type comparison struct {
	out      *report.Writer                               // Destination for tables and failures.
	baseline *report.Report                               // Reference workload for compatibility checks.
	order    []report.IngestionSettings                   // Profiles in selection order.
	groups   map[report.IngestionSettings][]report.Report // Verified repeats per profile.
	failure  error                                        // Any rejected round prevents ranking.
}

// newComparison allocates a summary for a single workload.
func newComparison(out io.Writer) *comparison {
	return &comparison{
		out:    report.NewWriter(out),
		groups: make(map[report.IngestionSettings][]report.Report),
	}
}

// Summary compares selected reports or replays the original suite order.
func Summary(out io.Writer, dir, selection string) error {
	names, err := reportNames(dir, selection)
	if err != nil {
		return err
	}

	c := newComparison(out)
	for _, name := range names {
		if err := c.add(filepath.Join(dir, name), nil); err != nil {
			c.fail(name, err)
		}
	}

	return c.print()
}

// reportNames expands filename patterns without invoking a shell.
func reportNames(dir, selection string) ([]string, error) {
	if selection == "" {
		data, err := os.ReadFile(filepath.Join(dir, "rounds.txt"))
		if err == nil {
			return manifestNames(string(data))
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		selection = "*.json"
	}

	return expandReports(os.DirFS(dir), strings.Fields(selection))
}

// manifestNames accepts only distinct JSON filenames within the suite directory.
func manifestNames(data string) ([]string, error) {
	names := strings.Fields(data)
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if filepath.Base(name) != name || filepath.Ext(name) != ".json" || seen[name] {
			return nil, fmt.Errorf("invalid or duplicate suite filename %q", name)
		}
		seen[name] = true
	}

	return names, nil
}

// expandReports preserves pattern order and counts each file once.
func expandReports(dir fs.FS, patterns []string) ([]string, error) {
	var names []string
	seen := make(map[string]bool)

	for _, pattern := range patterns {
		if filepath.Base(pattern) != pattern {
			return nil, fmt.Errorf("expected a filename pattern, got %q", pattern)
		}

		matches, err := fs.Glob(dir, pattern)
		if err != nil {
			return nil, err
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("no reports matching %q", pattern)
		}

		for _, name := range matches {
			if seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}

	return names, nil
}

// add verifies database accounting before admitting a sample to the ranking.
func (c *comparison) add(path string, expected *report.IngestionSettings) error {
	r, err := report.Read(path)
	if err != nil {
		return err
	}

	var p report.IngestionSettings
	if r.Ingestion != nil {
		p = *r.Ingestion
	}
	if expected != nil && *expected != p {
		return errors.New("unexpected ingestion settings")
	}

	if c.baseline == nil {
		c.baseline = &r
	}
	if !comparable(*c.baseline, r) {
		return errors.New("workload, revision or environment differs from baseline")
	}

	if len(c.groups[p]) == 0 {
		c.order = append(c.order, p)
	}
	c.groups[p] = append(c.groups[p], r)
	return nil
}

// comparable permits ingestion changes under otherwise matching recorded conditions.
func comparable(a, b report.Report) bool {

	return a.Workload == b.Workload && a.Revision == b.Revision &&
		a.Topology == b.Topology && a.ProcessCount == b.ProcessCount &&
		a.CPUsPerProcess == b.CPUsPerProcess && a.MemoryPerProcess == b.MemoryPerProcess &&
		a.SchedulerBatchSize == b.SchedulerBatchSize && (a.Extended == nil) == (b.Extended == nil) &&
		profileMode(a) == profileMode(b)
}

// profileMode identifies runs with different profiling overhead.
func profileMode(r report.Report) string {
	if r.Profile == nil {
		return ""
	}
	return r.Profile.Mode
}

// fail records a rejected sample and prevents a partial suite from declaring a winner.
func (c *comparison) fail(name string, err error) {
	c.out.Printf("FAILED %s: %v\n", name, err)
	c.failure = errors.Join(c.failure, fmt.Errorf("%s: %w", name, err))
}

// median returns the middle measurement or the midpoint of the central pair.
func median(values []float64) float64 {
	slices.Sort(values)
	n := len(values)
	return (values[(n-1)/2] + values[n/2]) / 2
}
