// Package cli validates reliability test configuration.
package cli

import (
	"errors"

	"github.com/containeroo/tinyflags"
)

// Flags selects the test mode and optional CI database.
type Flags struct {
	// Coverage enables cross-package coverage instead of the race suite.
	Coverage bool
	// Packages contains positional Go package patterns for coverage mode.
	Packages []string
	// DatabaseURL selects an existing database instead of a disposable container.
	DatabaseURL string
}

// Parse validates the reliability invocation before starting PostgreSQL.
func Parse(args []string) (Flags, error) {
	var config Flags

	tf := tinyflags.NewFlagSet("echo-test-reliability", tinyflags.ContinueOnError)
	tf.BoolVar(&config.Coverage, "coverage", false, "Run cross-package coverage instead of race tests")
	tf.StringVar(&config.DatabaseURL, "database-url", "", "Existing test database URL").
		Env("ECHO_TEST_DATABASE_URL").OverriddenValueMaskFn(tinyflags.MaskFirstLastLimit(5))

	if err := tf.Parse(args); err != nil {
		return config, err
	}

	config.Packages = tf.Args()

	if !config.Coverage && len(config.Packages) != 0 {
		return config, errors.New("package arguments require --coverage")
	}

	if config.Coverage && len(config.Packages) == 0 {
		return config, errors.New("coverage requires at least one Go package pattern")
	}

	return config, nil
}
