package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// ConfigurationResult summarizes committed resource changes without revealing settings.
type ConfigurationResult struct {
	// Created counts newly provisioned resources.
	Created int
	// Updated counts changed or adopted resources, including revision-only updates.
	Updated int
	// Unchanged counts resources left untouched.
	Unchanged int
}

// ReconcileConfiguration applies one application-validated deployment snapshot atomically under the organization lock.
func (s *Store) ReconcileConfiguration(ctx context.Context, cfg configuration.Configuration) (ConfigurationResult, error) {
	if err := cfg.Validate(); err != nil {
		return ConfigurationResult{}, err
	}
	if err := s.validateConfiguredPreferences(cfg); err != nil {
		return ConfigurationResult{}, err
	}

	var result ConfigurationResult
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return s.reconcileConfiguration(ctx, tx, cfg, &result)
	})
	if err != nil {
		var state interface{ SQLState() string }
		if errors.As(err, &state) {
			return ConfigurationResult{}, fmt.Errorf("configuration transaction failed (%s)", state.SQLState())
		}
		return ConfigurationResult{}, err
	}

	return result, nil
}

// validateConfiguredPreferences retains repository-level icon and notification checks.
func (s *Store) validateConfiguredPreferences(cfg configuration.Configuration) error {
	for _, g := range cfg.Groups {
		// Previously configured service logos remain valid and render as folders.
		if id := g.Spec.Icon; !group.BuiltinIcon(id) && (s.icons == nil || !s.icons.Contains(id)) {
			return fmt.Errorf("%s: unknown group icon %q", g.Origin, id)
		}
	}
	for _, receiver := range cfg.Receivers {
		if err := signal.ValidateReceiverPreferences(receiver.Spec.Record(), s.icons); err != nil {
			return fmt.Errorf("%s: invalid receiver preferences", receiver.Origin)
		}
	}

	return nil
}

// reconcileConfiguration serializes all resource changes in a single transaction.
func (s *Store) reconcileConfiguration(ctx context.Context, tx pgx.Tx, cfg configuration.Configuration, result *ConfigurationResult) error {
	if err := lockOrganization(ctx, tx); err != nil {
		return err
	}

	r := configurationReconciler{
		store:     s,
		tx:        tx,
		groups:    map[string]string{},
		receivers: map[string]string{},
		result:    result,
	}
	return r.apply(ctx, cfg)
}

// configurationDigest fingerprints typed desired settings independently of file placement.
func configurationDigest(value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, errors.New("encode configuration fingerprint")
	}

	digest := sha256.Sum256(encoded)
	return digest[:], nil
}

// sealConfigurationDigest encrypts a fingerprint so the database does not expose secret guesses.
func (s *Store) sealConfigurationDigest(identity string, digest []byte) []byte {
	return s.cipher.Seal(nil, nil, digest, []byte("configuration\x00"+identity))
}

// matchesConfigurationDigest authenticates the persisted fingerprint before comparing it.
func (s *Store) matchesConfigurationDigest(identity string, sealed, digest []byte) bool {
	if len(sealed) < s.cipher.Overhead() {
		return false
	}

	plain, err := s.cipher.Open(nil, nil, sealed, []byte("configuration\x00"+identity))

	return err == nil && bytes.Equal(plain, digest)
}

// configurationReconciler owns the transaction and resolved references for one snapshot.
type configurationReconciler struct {
	// store encrypts sensitive settings and fingerprints.
	store *Store
	// tx owns all writes and dependency lookups.
	tx pgx.Tx
	// groups maps configuration keys to immutable group IDs.
	groups map[string]string
	// receivers maps scoped receiver keys to immutable receiver IDs.
	receivers map[string]string
	// result accumulates changes committed in this transaction.
	result *ConfigurationResult
}

// apply reconciles resources in dependency order with per-resource revision checks.
func (r configurationReconciler) apply(ctx context.Context, cfg configuration.Configuration) error {
	for _, v := range cfg.Groups {
		if err := r.group(ctx, v); err != nil {
			return configurationResourceError(v.Origin, err)
		}
	}

	for _, v := range cfg.Secrets {
		if err := r.secret(ctx, v); err != nil {
			return configurationResourceError(v.Origin, err)
		}
	}

	for _, v := range cfg.Receivers {
		if err := r.receiver(ctx, v); err != nil {
			return configurationResourceError(v.Origin, err)
		}
	}

	for _, v := range cfg.Signals {
		if err := r.signal(ctx, v); err != nil {
			return configurationResourceError(v.Origin, err)
		}
	}

	return nil
}

// configurationResourceError preserves actionable safe errors and suppresses database detail containing values.
func configurationResourceError(origin string, err error) error {
	if errors.Is(err, group.ErrQuota) {
		return fmt.Errorf("%s: %w", origin, group.ErrQuota)
	}
	if safe, ok := errors.AsType[*configurationConflict](err); ok {
		return fmt.Errorf("%s: %w", origin, safe)
	}

	if field, ok := errors.AsType[*signal.FieldError](err); ok {
		return fmt.Errorf("%s: %s", origin, field.Message)
	}

	return fmt.Errorf("%s: unable to reconcile resource (%s)", origin, configurationErrorKind(err))
}

// configurationErrorKind returns a safe SQLSTATE or cancellation category instead of a raw database error.
func configurationErrorKind(err error) string {
	type sqlState interface{ SQLState() string }
	var state sqlState
	if errors.As(err, &state) {
		return state.SQLState()
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline exceeded"
	}
	return "invalid or conflicting resource"
}

// configurationConflict carries a safe resource ownership or adoption error.
type configurationConflict struct {
	// message describes the ownership conflict without exposing values.
	message string
}

// Error returns the safe ownership diagnostic.
func (e *configurationConflict) Error() string { return e.message }

// managedIdentity is the existing immutable ID, revision and encrypted desired-state fingerprint.
type managedIdentity struct {
	// id identifies the existing row, or is empty for creation.
	id string
	// digest records the previously applied definition.
	digest []byte
	// revision protects previously versioned resources from stale definitions.
	revision *int64
}

// resolveManaged finds a managed resource or verifies explicit adoption within the same scope.
func resolveManaged(ctx context.Context, tx pgx.Tx, lookup, adoptLookup, groupID string, i configuration.Identity) (managedIdentity, error) {
	var current managedIdentity
	err := tx.QueryRow(ctx, lookup, groupID, i.Name).Scan(&current.id, &current.digest, &current.revision)
	if err == nil {
		if i.AdoptID != "" && i.AdoptID != current.id {
			return managedIdentity{}, &configurationConflict{"adopt-id does not match the managed resource"}
		}
		return current, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return managedIdentity{}, err
	}
	if i.AdoptID == "" {
		return managedIdentity{}, nil
	}

	err = tx.QueryRow(ctx, adoptLookup, groupID, i.AdoptID).Scan(&current.id)
	if errors.Is(err, pgx.ErrNoRows) {
		return managedIdentity{}, &configurationConflict{"adopt-id must identify an unmanaged resource in the declared scope"}
	}

	return current, err
}

// checkResourceRevision rejects stale definitions and prevents disabling revision protection by omission.
func checkResourceRevision(previous, next *int64, identical bool) error {
	if previous == nil {
		return nil
	}
	if next == nil {
		return &configurationConflict{"metadata.revision is required for an already versioned resource"}
	}
	if *next < *previous {
		return &configurationConflict{fmt.Sprintf("resource revision %d is older than applied revision %d", *next, *previous)}
	}
	if *next == *previous && !identical {
		return &configurationConflict{"resource changed without increasing its revision"}
	}
	return nil
}

// skipUnchanged checks revision protection and records revision-only updates without rewriting settings.
func (r configurationReconciler) skipUnchanged(ctx context.Context, query, kind string, current managedIdentity, identity configuration.Identity, digest []byte) (bool, error) {
	identical := current.id != "" && r.store.matchesConfigurationDigest(kind+"/"+current.id, current.digest, digest)
	if err := checkResourceRevision(current.revision, identity.Revision, identical); err != nil {
		return false, err
	}
	if !identical {
		return false, nil
	}

	if identity.Revision != nil && (current.revision == nil || *identity.Revision > *current.revision) {
		return true, r.mark(ctx, query, kind, current.id, identity, false, digest)
	}

	r.result.Unchanged++
	return true, nil
}

// mark persists ownership, revision and fingerprint and records the action after a resource write.
func (r configurationReconciler) mark(ctx context.Context, query, kind, id string, identity configuration.Identity, created bool, digest []byte) error {
	sealed := r.store.sealConfigurationDigest(kind+"/"+id, digest)
	if _, err := r.tx.Exec(ctx, query, id, identity.Name, sealed, identity.Revision); err != nil {
		return err
	}

	if created {
		r.result.Created++
		return nil
	}

	r.result.Updated++
	return nil
}
