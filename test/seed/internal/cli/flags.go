// Package cli parses the development database and fixture options.
package cli

import (
	"errors"
	"fmt"

	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/signal"
	"github.com/containeroo/echo/test/internal/fixture"

	"github.com/containeroo/tinyflags"
)

// Flags holds the validated local database and fixture configuration.
type Flags struct {
	// PostgresPort identifies the local PostgreSQL listener.
	PostgresPort int
	// EncryptionKey protects persisted Receiver settings.
	EncryptionKey string
	// Options selects the example data.
	Options fixture.Options
	// Receiver configures the sample delivery destination.
	Receiver signal.ReceiverSettings
}

// Parse accepts the existing Make environment and explicit CLI overrides.
func Parse(args []string) (Flags, error) {
	var config Flags
	var managementPort int
	var receiverURL string

	tf := tinyflags.NewFlagSet("echo-test-seed", tinyflags.ContinueOnError)
	tf.NoPositional()
	tf.IntVar(&config.PostgresPort, "postgres-port", 0, "Local PostgreSQL port").
		Env("DEMO_POSTGRES_PORT").Required().Validate(tinyflags.Between(1, 65535))
	tf.IntVar(&managementPort, "management-port", 0, "Local management port for dummy receivers").
		Env("DEMO_MANAGEMENT_PORT").Validate(tinyflags.Between(0, 65535))
	tf.StringVar(&config.EncryptionKey, "encryption-key", "", "Receiver encryption key").
		Env("DEMO_ENCRYPTION_KEY").Required().OverriddenValueMaskFn(tinyflags.MaskFirstLastLimit(5))
	tf.StringVar(&receiverURL, "receiver-url", "", "Optional demo webhook destination").Env("DEMO_RECEIVER_URL")

	options := fixture.RegisterFlags(tf, fixture.Demo, true)

	if err := tf.Parse(args); err != nil {
		return config, err
	}

	receiver, err := demoReceiver(receiverURL, managementPort)
	if err != nil {
		return config, err
	}

	config.Options = *options
	config.Receiver = receiver

	return config, nil
}

// demoReceiver validates the sample webhook with the normal notification validator.
func demoReceiver(url string, managementPort int) (signal.ReceiverSettings, error) {
	settings := signal.ReceiverSettings{
		URL:    url,
		Method: "POST",
	}

	if settings.URL == "" {
		if managementPort == 0 {
			return settings, errors.New("management port required when no receiver URL is configured")
		}

		settings.URL = fmt.Sprintf("http://127.0.0.1:%d/healthz", managementPort)
		settings.Method = "GET"
	}

	receiver := signal.Receiver{
		Kind:     signal.ReceiverWebhook,
		Settings: settings,
	}

	if err := notification.Validate(receiver); err != nil {
		return settings, errors.New("invalid demo receiver URL or settings")
	}

	return settings, nil
}
