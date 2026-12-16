package fixture

import (
	"fmt"
	"strconv"
	"time"

	"github.com/containeroo/tinyflags"
)

// RegisterFlags binds the common fixture options, optionally honoring local development overrides.
func RegisterFlags(tf *tinyflags.FlagSet, profile Profile, environment bool) *Options {
	options := &Options{}
	var randomSeed, referenceTime string

	profileFlag := tinyflags.EnumVar(tf, &options.Profile, "profile", profile, "Fixture profile", Minimal, Screenshots, Demo, Large)
	seedFlag := tf.StringVar(&randomSeed, "random-seed", "1", "Unsigned 64-bit random seed")
	timeFlag := tf.StringVar(&referenceTime, "reference-time", "", "Historical reference time (RFC3339)")

	if environment {
		profileFlag.Env("SEED_PROFILE")
		seedFlag.Env("SEED_RANDOM_SEED")
		timeFlag.Env("SEED_REFERENCE_TIME")
	}

	tf.Validate(func() error {
		return applyHistoryOptions(options, randomSeed, referenceTime)
	})

	return options
}

// applyHistoryOptions validates fixture-specific formats not represented by generic flags.
func applyHistoryOptions(options *Options, randomSeed, referenceTime string) error {
	seed, err := strconv.ParseUint(randomSeed, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid random seed: %w", err)
	}

	options.Seed = seed
	options.Now = time.Time{}

	if referenceTime == "" {
		return nil
	}

	now, err := time.Parse(time.RFC3339, referenceTime)
	if err != nil {
		return fmt.Errorf("invalid reference time: %w", err)
	}

	options.Now = now.UTC()

	return nil
}
