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
		if err := demoPing(ctx, tx, id, now.Add(-time.Minute)); err != nil {
			return err
		}
		code := 7
		return demoReport(ctx, tx, id, protocol.RunReport{
			Action: protocol.RunFailure, ExitCode: &code,
			FailureMessage: "Snapshot aborted: insufficient space on destination filesystem.",
		}, now)
	case "search-index":
		if err := demoPing(ctx, tx, id, now.Add(-time.Minute)); err != nil {
			return err
		}
		return demoReport(ctx, tx, id, protocol.RunReport{ID: uuid.NewV7().String(), Action: protocol.RunStart}, now)
	case "cert-renewal":
		return seedDemoPause(ctx, tx, id, now)
	}
	return nil // Weekly report deliberately remains waiting for its first report.
}

// demoReport applies a trusted fixture report to a newly inserted signal owned by this transaction.
func demoReport(ctx context.Context, tx *postgres.ResourceTransaction, id string, report protocol.RunReport, at time.Time) error {
	return tx.ReportAt(ctx, id, report, at)
}

// demoPing writes an ordinary successful report using the real lifecycle code.
func demoPing(ctx context.Context, tx *postgres.ResourceTransaction, id string, at time.Time) error {
	return demoReport(ctx, tx, id, protocol.RunReport{Action: protocol.RunSuccess}, at)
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
	if err := demoReport(ctx, tx, id, protocol.RunReport{ID: rid, Action: protocol.RunStart}, finished.Add(-duration)); err != nil {
		return err
	}
	code := 0
	report := protocol.RunReport{ID: rid, Action: protocol.RunSuccess, ExitCode: &code}
	if failed {
		code = 1
		report.Action = protocol.RunFailure
		report.FailureMessage = "Backup aborted: insufficient space on destination filesystem."
	}
	return demoReport(ctx, tx, id, report, finished)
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
		return demoReport(ctx, tx, id, protocol.RunReport{Action: protocol.RunFailure}, now)
	}
	return nil
}

// seedLargeJob generates four weeks of reproducible durations with distinct stable and degraded patterns.
func seedLargeJob(ctx context.Context, tx *postgres.ResourceTransaction, id, alias string, options Options) error {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(alias))
	random := rand.New(rand.NewPCG(options.Seed, hash.Sum64()))
	pattern := hash.Sum64() % 4
	for day := 27; day >= 0; day-- {
		seconds := 55 + random.IntN(11)
		if pattern == 1 && day <= 4 {
			seconds *= 3
		}
		if pattern == 2 && day >= 3 && day <= 7 {
			seconds *= 3
		}
		failed := pattern == 3 && day == 0
		if err := seedDemoRun(ctx, tx, id, options.Now.Add(-time.Duration(day)*24*time.Hour), time.Duration(seconds)*time.Second, failed); err != nil {
			return err
		}
	}
	return nil
}
