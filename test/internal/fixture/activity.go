package fixture

import (
	"context"
	"hash/fnv"
	"math/rand/v2"
	"strings"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/pkg/protocol"
)

// seedActivity replays synthetic timestamps through the actual report lifecycle.
func seedActivity(ctx context.Context, tx *postgres.ResourceTransaction, id, alias string, options Options) error {
	now := options.Now
	if options.Profile == Minimal {
		return seedMinimal(ctx, tx, id, alias, now)
	}
	if strings.HasPrefix(alias, "demo-job-") {
		return seedLargeJob(ctx, tx, id, alias, options)
	}
	switch alias {
	case "database-backup":
		return seedDemoBackup(ctx, tx, id, now)
	case "cluster-health":
		if options.Profile == Screenshots {
			return demoPing(ctx, tx, id, now)
		}
		return seedDemoPings(ctx, tx, id, now)
	case "nightly-snapshots":
		return seedFailedSnapshot(ctx, tx, id, now)
	case "search-index":
		return seedRunningIndex(ctx, tx, id, now)
	case "cert-renewal":
		return seedDemoPause(ctx, tx, id, now)
	}
	return nil // Weekly report deliberately remains waiting for its first report.
}

// seedFailedSnapshot records a failed backup after a previously healthy ping.
func seedFailedSnapshot(ctx context.Context, tx *postgres.ResourceTransaction, id string, now time.Time) error {
	if err := demoPing(ctx, tx, id, now.Add(-time.Minute)); err != nil {
		return err
	}

	code := 7
	report := protocol.RunReport{
		Action:         protocol.RunFailure,
		ExitCode:       &code,
		FailureMessage: "Snapshot aborted: insufficient space on destination filesystem.",
	}

	return tx.ReportAt(ctx, id, report, now)
}

// seedRunningIndex leaves a correlated execution in progress for the UI fixture.
func seedRunningIndex(ctx context.Context, tx *postgres.ResourceTransaction, id string, now time.Time) error {
	if err := demoPing(ctx, tx, id, now.Add(-time.Minute)); err != nil {
		return err
	}

	report := protocol.RunReport{
		ID:     uuid.NewV7().String(),
		Action: protocol.RunStart,
	}

	return tx.ReportAt(ctx, id, report, now)
}

// demoPing writes an ordinary successful report using the real lifecycle code.
func demoPing(ctx context.Context, tx *postgres.ResourceTransaction, id string, at time.Time) error {
	return tx.ReportAt(ctx, id, protocol.RunReport{Action: protocol.RunSuccess}, at)
}

// seedDemoBackup replays fourteen daily runs and three recent anomalous successes.
func seedDemoBackup(ctx context.Context, tx *postgres.ResourceTransaction, id string, now time.Time) error {
	// The same representative durations used by the screenshot fixture, oldest first.
	durations := []int{252, 276, 258, 288, 246, 270, 282, 258, 306, 246, 288, 186, 258, 270}
	for i, seconds := range durations {
		finished := now.Add(-time.Duration(len(durations)-1-i)*24*time.Hour - time.Hour)

		if err := seedDemoRun(ctx, tx, id, finished, time.Duration(seconds)*time.Second, i == 11); err != nil {
			return err
		}
	}
	for i, seconds := range []int{480, 540, 600} {
		finished := now.Add(-time.Duration(2-i) * 15 * time.Minute)

		if err := seedDemoRun(ctx, tx, id, finished, time.Duration(seconds)*time.Second, false); err != nil {
			return err
		}
	}
	return nil
}

// seedDemoRun records a correlated measured execution without sleeping or modifying stored durations.
func seedDemoRun(ctx context.Context, tx *postgres.ResourceTransaction, id string, finished time.Time, duration time.Duration, failed bool) error {
	rid := uuid.NewV7().String()
	start := protocol.RunReport{
		ID:     rid,
		Action: protocol.RunStart,
	}

	if err := tx.ReportAt(ctx, id, start, finished.Add(-duration)); err != nil {
		return err
	}

	code := 0
	report := protocol.RunReport{
		ID:       rid,
		Action:   protocol.RunSuccess,
		ExitCode: &code,
	}
	if failed {
		code = 1
		report.Action = protocol.RunFailure
		report.FailureMessage = "Backup aborted: insufficient space on destination filesystem."
	}
	return tx.ReportAt(ctx, id, report, finished)
}

// seedDemoPings creates a day of five-minute monitoring history, ending with a fresh ping.
func seedDemoPings(ctx context.Context, tx *postgres.ResourceTransaction, id string, now time.Time) error {
	for n := 288; n >= 0; n-- {
		if err := demoPing(ctx, tx, id, now.Add(-time.Duration(n)*5*time.Minute)); err != nil {
			return err
		}
	}
	return nil
}

// seedDemoPause produces a genuine pause interval and activity event.
func seedDemoPause(ctx context.Context, tx *postgres.ResourceTransaction, id string, now time.Time) error {
	if err := demoPing(ctx, tx, id, now.Add(-time.Minute)); err != nil {
		return err
	}

	return tx.PauseAt(ctx, id, signal.PauseRequest{Mode: signal.PauseUntilPing}, now)
}

// seedMinimal preserves the original six-signal E2E fixture without execution settings.
func seedMinimal(ctx context.Context, tx *postgres.ResourceTransaction, id, alias string, now time.Time) error {
	if alias == "weekly-report" {
		return nil
	}

	if err := demoPing(ctx, tx, id, now); err != nil {
		return err
	}

	if alias == "nightly-snapshots" {
		return tx.ReportAt(ctx, id, protocol.RunReport{Action: protocol.RunFailure}, now)
	}
	return nil
}

// seedLargeJob generates four weeks of reproducible durations with distinct stable and degraded patterns.
func seedLargeJob(ctx context.Context, tx *postgres.ResourceTransaction, id, alias string, options Options) error {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(alias))
	random := rand.New(rand.NewPCG(options.Seed, hash.Sum64()))
	pattern := runtimePattern(hash.Sum64() % 4)
	for day := 27; day >= 0; day-- {
		seconds := 55 + random.IntN(11)
		if pattern.slow(day) {
			seconds *= 3
		}
		failed := pattern == patternFailed && day == 0

		if err := seedDemoRun(ctx, tx, id, options.Now.Add(-time.Duration(day)*24*time.Hour), time.Duration(seconds)*time.Second, failed); err != nil {
			return err
		}
	}
	return nil
}

// runtimePattern selects the deterministic history shape of an additional example job.
type runtimePattern uint64

const (
	// patternStable has ordinary successful executions throughout the period.
	patternStable runtimePattern = iota
	// patternDegraded has sustained slowdown over the most recent five days.
	patternDegraded
	// patternRecovered has a past slowdown followed by normal runtime.
	patternRecovered
	// patternFailed ends with a failed execution.
	patternFailed
)

// slow reports whether the chosen historical day belongs to a slowdown episode.
func (p runtimePattern) slow(day int) bool {
	switch p {
	case patternDegraded:
		return day <= 4
	case patternRecovered:
		return day >= 3 && day <= 7
	case patternStable, patternFailed:
		return false
	}

	return false
}
