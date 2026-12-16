package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

const (
	// demoInfrastructureName identifies the local development infrastructure group.
	demoInfrastructureName = "Demo Infrastructure"
	// demoApplicationsName identifies the local development applications group.
	demoApplicationsName = "Demo Applications"
)

// SeedDemo creates the editable development fixture in one transaction. It is called only by the local seed command.
// An existing complete fixture is left untouched; a partial fixture or conflicting alias is rejected.
func (s *Store) SeedDemo(ctx context.Context, receiverURL, method string) (bool, error) {
	var created bool
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockOrganization(ctx, tx); err != nil {
			return err
		}

		present, err := demoPresent(ctx, tx)
		if err != nil || present {
			return err
		}

		if err := s.createDemo(ctx, tx, receiverURL, method); err != nil {
			return err
		}

		created = true

		return nil
	})
	return created && err == nil, err
}

// demoPresent distinguishes a complete prior fixture from conflicting or partially removed resources.
func demoPresent(ctx context.Context, tx pgx.Tx) (bool, error) {
	var groups, aliases, matched, receivers int
	err := tx.QueryRow(ctx, `
WITH expected(alias, group_name) AS (
    VALUES ('database-backup', $1::text), ('cluster-health', $1),
           ('nightly-snapshots', $1), ('search-index', $2::text),
           ('weekly-report', $2), ('cert-renewal', $2)
)
SELECT
    (SELECT count(*) FROM groups WHERE lower(name) IN (lower($1), lower($2))),
    (SELECT count(*) FROM signals s JOIN expected e ON s.ping_alias = e.alias),
    (SELECT count(*) FROM signals s JOIN expected e ON s.ping_alias = e.alias
        JOIN groups g ON g.id = s.group_id WHERE g.name = e.group_name),
    (SELECT count(*) FROM receivers r JOIN groups g ON g.id = r.group_id
        WHERE (g.name = $1 AND r.name IN ('Slack', 'Alertmanager'))
           OR (g.name = $2 AND r.name = 'Discord'))
`, demoInfrastructureName, demoApplicationsName).Scan(&groups, &aliases, &matched, &receivers)
	if err != nil {
		return false, err
	}
	if groups == 0 && aliases == 0 {
		return false, nil
	}
	if groups == 2 && aliases == 6 && matched == 6 && receivers == 3 {
		return true, nil
	}
	return false, errors.New("partial demo or conflicting names/aliases; remove only the conflicting demo resources before reseeding")
}

// demoResources holds the group and receiver identities used by the example signals.
type demoResources struct {
	// infrastructure owns backup and cluster signals.
	infrastructure string
	// applications owns application signals.
	applications string
	// slack receives backup notifications.
	slack string
	// alertmanager receives cluster notifications.
	alertmanager string
	// discord receives application notifications.
	discord string
}

// createDemo persists the sample groups, encrypted receivers, signals and their activity together.
func (s *Store) createDemo(ctx context.Context, tx pgx.Tx, receiverURL, method string) error {
	resources, err := s.createDemoResources(ctx, tx, receiverURL, method)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Second)
	examples, err := demoSignals(resources)
	if err != nil {
		return err
	}
	for _, example := range examples {
		if err := signal.ValidateSignal(example.record); err != nil {
			return err
		}
		id, err := persistSignal(ctx, tx, example.group, example.record, signalReplace)
		if err != nil {
			return fmt.Errorf("create demo signal %s: %w", example.record.Title, err)
		}
		if err := seedDemoActivity(ctx, tx, id, example.record.PingAlias, now); err != nil {
			return fmt.Errorf("seed activity for %s: %w", example.record.Title, err)
		}
	}
	return nil
}

// createDemoResources uses the same encrypted receiver persistence as regular configuration.
func (s *Store) createDemoResources(ctx context.Context, tx pgx.Tx, receiverURL, method string) (demoResources, error) {
	var r demoResources
	var err error

	r.infrastructure, err = persistGroup(ctx, tx, "", demoInfrastructureName)
	if err != nil {
		return r, err
	}

	r.applications, err = persistGroup(ctx, tx, "", demoApplicationsName)
	if err != nil {
		return r, err
	}

	r.slack, err = s.createDemoReceiver(ctx, tx, r.infrastructure, "Slack", "slack", receiverURL, method)
	if err != nil {
		return r, err
	}

	r.alertmanager, err = s.createDemoReceiver(ctx, tx, r.infrastructure, "Alertmanager", "alertmanager", receiverURL, method)
	if err != nil {
		return r, err
	}

	r.discord, err = s.createDemoReceiver(ctx, tx, r.applications, "Discord", "discord", receiverURL, method)

	return r, err
}

// createDemoReceiver stores a harmless local webhook or the explicitly configured collector.
func (s *Store) createDemoReceiver(ctx context.Context, tx pgx.Tx, groupID, name, iconID, url, method string) (string, error) {
	r := signal.Receiver{
		Name: name,
		Kind: signal.ReceiverWebhook,
		Icon: iconID,
		Settings: signal.ReceiverSettings{
			URL:    url,
			Method: method,
		},
	}

	if err := signal.ValidateReceiverPreferences(r, s.icons); err != nil {
		return "", err
	}

	return s.persistReceiver(ctx, tx, groupID, r, "")
}

// demoSignal pairs the editable example configuration with its owning group.
type demoSignal struct {
	// group is the owning group ID.
	group string
	// record is the signal's validated configuration.
	record signal.Record
}

// demoSignals mirrors the six screenshot examples without requiring a browser session.
func demoSignals(r demoResources) ([]demoSignal, error) {
	token, err := security.Generate()
	if err != nil {
		return nil, err
	}

	return []demoSignal{
		{
			group: r.infrastructure,
			record: signal.Record{
				Title:       "Database backup",
				PingAlias:   "database-backup",
				Description: "Daily backup to object storage",
				Labels:      signal.Labels{"environment": "production", "service": "postgresql"},
				Schedule: signal.Schedule{
					ExpectedEvery: 24 * time.Hour,
					GracePeriod:   30 * time.Minute,
				},
				MaxRuntime:       2 * time.Hour,
				FailureMessages:  true,
				SuccessSummaries: true,
				Degradation: signal.DegradationPolicy{
					Percent:     50,
					Minimum:     10 * time.Second,
					Consecutive: 3,
				},
				Receivers: []string{r.slack},
			},
		},
		{
			group: r.infrastructure,
			record: signal.Record{
				Title:     "Kubernetes health",
				PingAlias: "cluster-health",
				Schedule: signal.Schedule{
					ExpectedEvery: 5 * time.Minute,
					GracePeriod:   2 * time.Minute,
				},
				Receivers: []string{r.alertmanager},
			},
		},
		{
			group: r.infrastructure,
			record: signal.Record{
				Title:       "Nightly snapshots",
				PingAlias:   "nightly-snapshots",
				Description: "Persistent volume snapshots",
				Labels:      signal.Labels{"environment": "production", "severity": "critical"},
				Schedule: signal.Schedule{
					Cron:        "0 2 * * *",
					Timezone:    "UTC",
					GracePeriod: time.Hour,
				},
				MaxRuntime:      time.Hour,
				FailureMessages: true,
				Receivers:       []string{r.slack, r.alertmanager},
			},
		},
		{
			group: r.applications,
			record: signal.Record{
				Title:     "Search index",
				PingAlias: "search-index",
				Labels:    signal.Labels{"environment": "staging"},
				Schedule: signal.Schedule{
					ExpectedEvery: time.Hour,
					GracePeriod:   10 * time.Minute,
				},
				MaxRuntime: 20 * time.Minute,
				Receivers:  []string{r.discord},
			},
		},
		{
			group: r.applications,
			record: signal.Record{
				Title:     "Weekly report",
				PingAlias: "weekly-report",
				Schedule: signal.Schedule{
					Cron:        "0 8 * * 1",
					Timezone:    "UTC",
					GracePeriod: 30 * time.Minute,
				},
				Receivers: []string{r.discord},
			},
		},
		{
			group: r.applications,
			record: signal.Record{
				Title:     "Certificate renewal",
				PingAlias: "cert-renewal",
				Schedule: signal.Schedule{
					ExpectedEvery: 24 * time.Hour,
					GracePeriod:   2 * time.Hour,
				},
				Secure:        true,
				PingTokenHash: security.Digest(token),
				Receivers:     []string{r.discord},
			},
		},
	}, nil
}
