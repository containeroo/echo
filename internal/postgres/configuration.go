package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// ConfigurationResult summarizes committed resource changes without revealing settings.
type ConfigurationResult struct {
	// Revision identifies the applied snapshot.
	Revision int64
	// Created counts newly provisioned resources.
	Created int
	// Updated counts changed or adopted resources.
	Updated int
	// Unchanged counts resources left untouched.
	Unchanged int
}

// ReconcileConfiguration applies one application-validated deployment snapshot atomically under the organization lock.
func (s *Store) ReconcileConfiguration(ctx context.Context, cfg configuration.Configuration) (ConfigurationResult, error) {
	if err := cfg.Validate(); err != nil {
		return ConfigurationResult{}, err
	}
	if err := s.validateConfiguredReceiverPreferences(cfg); err != nil {
		return ConfigurationResult{}, err
	}

	digest, err := configurationDigest(cfg)
	if err != nil {
		return ConfigurationResult{}, err
	}

	result := ConfigurationResult{Revision: cfg.Revision}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return s.reconcileConfiguration(ctx, tx, cfg, digest, &result)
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

// validateConfiguredReceiverPreferences retains repository-level icon and notification checks.
func (s *Store) validateConfiguredReceiverPreferences(cfg configuration.Configuration) error {
	for _, receiver := range cfg.Receivers {
		if err := signal.ValidateReceiverPreferences(receiver.Spec.Record(), s.icons); err != nil {
			return fmt.Errorf("%s: invalid receiver preferences", receiver.Origin)
		}
	}

	return nil
}

// reconcileConfiguration serializes writes and commits the new revision with all resource changes.
func (s *Store) reconcileConfiguration(ctx context.Context, tx pgx.Tx, cfg configuration.Configuration, digest []byte, result *ConfigurationResult) error {
	if err := lockOrganization(ctx, tx); err != nil {
		return err
	}

	apply, err := s.checkConfigurationRevision(ctx, tx, cfg.Revision, digest)
	if err != nil {
		return err
	}
	if !apply {
		result.Unchanged = len(cfg.Groups) + len(cfg.Secrets) + len(cfg.Receivers) + len(cfg.Signals)
		return nil
	}

	r := configurationReconciler{
		store:     s,
		tx:        tx,
		groups:    map[string]string{},
		receivers: map[string]string{},
		result:    result,
	}
	if err := r.apply(ctx, cfg); err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
INSERT INTO configuration_revision (singleton, revision, digest) VALUES (true, $1, $2)
ON CONFLICT (singleton) DO UPDATE SET revision = EXCLUDED.revision, digest = EXCLUDED.digest
`, cfg.Revision, s.sealConfigurationDigest("revision", digest))

	return err
}

// checkConfigurationRevision rejects stale revisions and conflicting snapshots at the same revision.
func (s *Store) checkConfigurationRevision(ctx context.Context, tx pgx.Tx, revision int64, digest []byte) (bool, error) {
	var previous int64
	var sealed []byte
	err := tx.QueryRow(ctx, `SELECT revision, digest FROM configuration_revision WHERE singleton`).Scan(&previous, &sealed)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}

	if revision < previous {
		return false, &configurationConflict{fmt.Sprintf("configuration revision %d is older than applied revision %d", revision, previous)}
	}
	if revision > previous {
		return true, nil
	}
	if !s.matchesConfigurationDigest("revision", sealed, digest) {
		return false, &configurationConflict{"configuration changed without increasing its revision"}
	}

	return false, nil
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
	// result accumulates changes committed together with the revision.
	result *ConfigurationResult
}

// apply reconciles resources in dependency order after the revision check.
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

// managedIdentity is the existing immutable ID and encrypted desired-state fingerprint.
type managedIdentity struct {
	// id identifies the existing row, or is empty for creation.
	id string
	// digest records the previously applied definition.
	digest []byte
}

// resolveManaged finds a managed resource or verifies explicit adoption within the same scope.
func resolveManaged(ctx context.Context, tx pgx.Tx, lookup, adoptLookup, groupID string, i configuration.Identity) (managedIdentity, error) {
	var current managedIdentity
	err := tx.QueryRow(ctx, lookup, groupID, i.Name).Scan(&current.id, &current.digest)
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

// unchanged compares a resource's encrypted fingerprint and counts a true no-op.
func (r configurationReconciler) unchanged(kind string, current managedIdentity, digest []byte) bool {
	identity := kind + "/" + current.id
	if current.id == "" || !r.store.matchesConfigurationDigest(identity, current.digest, digest) {
		return false
	}

	r.result.Unchanged++

	return true
}

// mark persists ownership and records the action after a resource write.
func (r configurationReconciler) mark(ctx context.Context, query, kind, id, key string, created bool, digest []byte) error {
	sealed := r.store.sealConfigurationDigest(kind+"/"+id, digest)
	if _, err := r.tx.Exec(ctx, query, id, key, sealed); err != nil {
		return err
	}

	if created {
		r.result.Created++
		return nil
	}

	r.result.Updated++

	return nil
}
