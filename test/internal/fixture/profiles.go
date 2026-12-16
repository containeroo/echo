package fixture

import (
	_ "embed"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/containeroo/echo/internal/configuration"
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
	options := Options{
		Profile: Profile(os.Getenv("SEED_PROFILE")),
		Seed:    1,
	}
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
		d.Signals = append(d.Signals, largeSignals()...)
	}

	return d, nil
}

// largeSignals adds predictable jobs for pagination and history inspection.
func largeSignals() []signalDefinition {
	const count = 40
	signals := make([]signalDefinition, 0, count)

	for i := 1; i <= count; i++ {
		signals = append(signals, signalDefinition{
			Group: "Applications",
			Spec: configuration.SignalSpec{
				Title:     fmt.Sprintf("Demo job %02d", i),
				PingAlias: fmt.Sprintf("demo-job-%02d", i),
				Labels: signal.Labels{
					"environment": "staging",
					"service":     "worker",
				},
				Schedule: configuration.Schedule{
					Every:       "24h",
					GracePeriod: "30m",
				},
				Execution: configuration.Execution{
					MaxRuntime:             "2h",
					FailureMessages:        true,
					DegradationPercent:     50,
					DegradationMinimum:     "10s",
					DegradationConsecutive: 3,
				},
				Receivers: []string{"Discord"},
			},
		})
	}

	return signals
}
