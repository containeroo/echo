// Package fixture defines reusable, editable monitoring examples for development and browser tests.
package fixture

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
	"go.yaml.in/yaml/v4"
)

// Profile selects the amount and type of synthetic activity.
type Profile string

const (
	// Minimal contains the stable six-signal browser fixture without execution history.
	Minimal Profile = "minimal"
	// Screenshots contains the curated execution and degradation examples.
	Screenshots Profile = "screenshots"
	// Demo contains the curated examples and a day of ordinary ping history.
	Demo Profile = "demo"
	// Large adds 40 signals for pagination and varied historical activity.
	Large Profile = "large"
)

// Options controls fixture scope, delivery destination and reproducible activity timestamps.
type Options struct {
	// Profile selects the example population.
	Profile Profile
	// GroupPrefix keeps local examples separate from existing groups.
	GroupPrefix string
	// Receiver configures the harmless dummy webhook destination.
	Receiver signal.ReceiverSettings
	// Now anchors all synthetic timestamps; zero selects the current time.
	Now time.Time
	// Seed controls the additional large-profile runtime variation.
	Seed uint64
}

// definitions is the shared editable resource configuration.
type definitions struct {
	// Groups lists group display names.
	Groups []string `yaml:"groups"`
	// Receivers lists group-local dummy receivers.
	Receivers []receiverDefinition `yaml:"receivers"`
	// Signals lists monitoring examples.
	Signals []signalDefinition `yaml:"signals"`
}

// receiverDefinition describes a dummy destination without embedding credentials.
type receiverDefinition struct {
	// Group owns the receiver.
	Group string `yaml:"group"`
	// Name is the display title and fixture reference.
	Name string `yaml:"name"`
	// Icon selects the catalog artwork.
	Icon string `yaml:"icon"`
}

// signalDefinition combines the real configuration schema with fixture scope.
type signalDefinition struct {
	// Group owns the signal.
	Group string `yaml:"group"`
	// Secure enables a randomly generated ping credential.
	Secure bool `yaml:"secure"`
	// Spec uses the production signal configuration schema.
	Spec configuration.SignalSpec `yaml:"spec"`
}

// exampleYAML is the single source of the six curated resource definitions.
//
//go:embed profiles/examples.yaml
var exampleYAML []byte

// Valid reports whether the profile is supported.
func (p Profile) Valid() bool {
	switch p {
	case Minimal, Screenshots, Demo, Large:
		return true
	}
	return false
}

// EnvironmentOptions reads the development profile and optional reproducible history controls.
func EnvironmentOptions() (Options, error) {
	options := Options{Profile: Profile(os.Getenv("SEED_PROFILE")), Seed: 1}
	if options.Profile == "" {
		options.Profile = Demo
	}
	if !options.Profile.Valid() {
		return options, fmt.Errorf("unknown seed profile %q", options.Profile)
	}
	if value := os.Getenv("SEED_RANDOM_SEED"); value != "" {
		seed, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return options, fmt.Errorf("invalid SEED_RANDOM_SEED: %w", err)
		}
		options.Seed = seed
	}
	if value := os.Getenv("SEED_REFERENCE_TIME"); value != "" {
		now, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return options, fmt.Errorf("invalid SEED_REFERENCE_TIME: %w", err)
		}
		options.Now = now.UTC()
	}
	return options, nil
}

// loadDefinitions decodes the shared resources and expands the large profile.
func loadDefinitions(profile Profile) (definitions, error) {
	var d definitions
	if !profile.Valid() {
		return d, fmt.Errorf("unknown seed profile %q", profile)
	}
	if err := yaml.Unmarshal(exampleYAML, &d); err != nil {
		return d, err
	}
	if profile == Minimal {
		for i := range d.Signals {
			d.Signals[i].Spec.Execution = configuration.Execution{}
		}
	}
	if profile == Large {
		for i := 1; i <= 40; i++ {
			d.Signals = append(d.Signals, signalDefinition{Group: "Applications", Spec: configuration.SignalSpec{
				Title: fmt.Sprintf("Demo job %02d", i), PingAlias: fmt.Sprintf("demo-job-%02d", i),
				Labels:    signal.Labels{"environment": "staging", "service": "worker"},
				Schedule:  configuration.Schedule{Every: "24h", GracePeriod: "30m"},
				Execution: configuration.Execution{MaxRuntime: "2h", FailureMessages: true, DegradationPercent: 50, DegradationMinimum: "10s", DegradationConsecutive: 3},
				Receivers: []string{"Discord"},
			}})
		}
	}
	return d, nil
}

// Seed atomically creates an example fixture and leaves an existing complete fixture unchanged.
func Seed(ctx context.Context, store *postgres.Store, options Options) (bool, error) {
	d, err := loadDefinitions(options.Profile)
	if err != nil {
		return false, err
	}
	if options.Now.IsZero() {
		options.Now = time.Now().UTC().Truncate(time.Second)
	}
	if err := notification.Validate(signal.Receiver{Kind: signal.ReceiverWebhook, Settings: options.Receiver}); err != nil {
		return false, err
	}
	var created bool
	err = store.WithResourceTransaction(ctx, func(tx *postgres.ResourceTransaction) error {
		present, err := existingFixture(ctx, tx, d, options.GroupPrefix)
		if err != nil || present {
			return err
		}
		if err := createResources(ctx, tx, d, options); err != nil {
			return err
		}
		created = true
		return nil
	})
	return created && err == nil, err
}

// existingFixture rejects incomplete examples and aliases belonging to unrelated resources.
func existingFixture(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, prefix string) (bool, error) {
	groups, aliases, matched, receivers := 0, 0, 0, 0
	for _, name := range d.Groups {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM groups WHERE lower(name) = lower($1)`, prefix+name).Scan(&count); err != nil {
			return false, err
		}
		groups += count
	}
	for _, definition := range d.Signals {
		var count, owned int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE g.name = $2)
FROM signals s JOIN groups g ON g.id = s.group_id WHERE s.ping_alias = $1`, definition.Spec.PingAlias, prefix+definition.Group).Scan(&count, &owned); err != nil {
			return false, err
		}
		aliases += count
		matched += owned
	}
	for _, definition := range d.Receivers {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM receivers r JOIN groups g ON g.id = r.group_id WHERE g.name = $1 AND r.name = $2`, prefix+definition.Group, definition.Name).Scan(&count); err != nil {
			return false, err
		}
		receivers += count
	}
	if groups == 0 && aliases == 0 {
		return false, nil
	}
	if groups == len(d.Groups) && aliases == len(d.Signals) && matched == len(d.Signals) && receivers == len(d.Receivers) {
		return true, nil
	}
	return false, errors.New("partial fixture or conflicting names/aliases; remove only the conflicting demo resources before reseeding")
}

// createResources resolves names to immutable IDs before importing the shared activity.
func createResources(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, options Options) error {
	groups := make(map[string]string)
	receivers := make(map[string]string)
	for _, name := range d.Groups {
		id, err := tx.CreateGroup(ctx, options.GroupPrefix+name)
		if err != nil {
			return err
		}
		groups[name] = id
	}
	for _, definition := range d.Receivers {
		id, err := tx.CreateReceiver(ctx, groups[definition.Group], signal.Receiver{Name: definition.Name, Kind: signal.ReceiverWebhook, Icon: definition.Icon, Settings: options.Receiver})
		if err != nil {
			return err
		}
		receivers[definition.Group+"/"+definition.Name] = id
	}
	for _, definition := range d.Signals {
		record, err := signalRecord(definition, receivers)
		if err != nil {
			return err
		}
		id, err := tx.CreateSignal(ctx, groups[definition.Group], record)
		if err != nil {
			return fmt.Errorf("create signal %s: %w", record.Title, err)
		}
		if err := seedActivity(ctx, tx, id, record.PingAlias, options); err != nil {
			return fmt.Errorf("seed activity for %s: %w", record.Title, err)
		}
	}
	return nil
}

// signalRecord uses production configuration conversion and resolves editable receiver IDs.
func signalRecord(definition signalDefinition, receivers map[string]string) (signal.Record, error) {
	resource := configuration.Signal{Spec: definition.Spec}
	if definition.Secure {
		token, err := security.Generate()
		if err != nil {
			return signal.Record{}, err
		}
		resource.Spec.PingToken = &configuration.Binding{}
		resource.TokenDigest = security.Digest(token)
	}
	record, err := resource.Record()
	if err != nil {
		return record, err
	}
	for _, name := range definition.Spec.Receivers {
		id, ok := receivers[definition.Group+"/"+name]
		if !ok {
			return record, fmt.Errorf("unknown receiver %s", name)
		}
		record.Receivers = append(record.Receivers, id)
	}
	return record, nil
}
