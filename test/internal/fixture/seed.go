// Package fixture defines reusable, editable monitoring examples for development and browser tests.
package fixture

import (
	"context"
	"fmt"
	"time"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/notification"
	"github.com/containeroo/echo/internal/postgres"
	"github.com/containeroo/echo/internal/security"
	"github.com/containeroo/echo/internal/signal"
)

// Seed atomically creates an example fixture and leaves an existing complete fixture unchanged.
func Seed(ctx context.Context, store *postgres.Store, options Options) (bool, error) {
	d, err := loadDefinitions(options.Profile)
	if err != nil {
		return false, err
	}

	if options.Now.IsZero() {
		options.Now = time.Now().UTC().Truncate(time.Second)
	}

	receiver := signal.Receiver{
		Kind:     signal.ReceiverWebhook,
		Settings: options.Receiver,
	}

	if err := notification.Validate(receiver); err != nil {
		return false, err
	}

	var created bool

	err = store.WithResourceTransaction(ctx, func(tx *postgres.ResourceTransaction) error {
		present, err := existingFixture(ctx, tx, d, options.GroupPrefix)
		if err != nil {
			return err
		}

		if present {
			return nil
		}

		if err := createResources(ctx, tx, d, options); err != nil {
			return err
		}

		created = true
		return nil
	})

	return created && err == nil, err
}

// createResources admits groups, receivers and signals in dependency order.
func createResources(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, options Options) error {
	groups, err := createGroups(ctx, tx, d, options.GroupPrefix)
	if err != nil {
		return err
	}

	receivers, err := createReceivers(ctx, tx, d, groups, options.Receiver)
	if err != nil {
		return err
	}

	for _, definition := range d.Signals {
		if err := createSignal(ctx, tx, definition, groups, receivers, options); err != nil {
			return err
		}
	}

	return nil
}

// createGroups returns the immutable IDs of the fixture groups.
func createGroups(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, prefix string) (map[string]string, error) {
	groups := make(map[string]string, len(d.Groups))
	for _, name := range d.Groups {
		id, err := tx.CreateGroup(ctx, prefix+name)
		if err != nil {
			return nil, fmt.Errorf("create group %s: %w", name, err)
		}

		groups[name] = id
	}

	return groups, nil
}

// createReceivers resolves group ownership before storing the shared webhook settings.
func createReceivers(ctx context.Context, tx *postgres.ResourceTransaction, d definitions, groups map[string]string, settings signal.ReceiverSettings) (map[string]string, error) {
	receivers := make(map[string]string, len(d.Receivers))
	for _, definition := range d.Receivers {
		receiver := signal.Receiver{
			Name:     definition.Name,
			Kind:     signal.ReceiverWebhook,
			Icon:     definition.Icon,
			Settings: settings,
		}

		id, err := tx.CreateReceiver(ctx, groups[definition.Group], receiver)
		if err != nil {
			return nil, fmt.Errorf("create receiver %s: %w", definition.Name, err)
		}

		receivers[definition.Group+"/"+definition.Name] = id
	}

	return receivers, nil
}

// createSignal admits one signal and replays the activity selected for it.
func createSignal(ctx context.Context, tx *postgres.ResourceTransaction, definition signalDefinition, groups, receivers map[string]string, options Options) error {
	record, err := signalSaveRequest(definition, receivers)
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

	return nil
}

// signalSaveRequest uses production configuration conversion and resolves editable receiver IDs.
func signalSaveRequest(definition signalDefinition, receivers map[string]string) (signal.SaveRequest, error) {
	resource := configuration.Signal{Spec: definition.Spec}

	if definition.Secure {
		token, err := security.Generate()
		if err != nil {
			return signal.SaveRequest{}, err
		}

		resource.Spec.PingToken = &configuration.Binding{}
		resource.TokenDigest = security.Digest(token)
	}

	record, err := resource.SaveRequest()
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
