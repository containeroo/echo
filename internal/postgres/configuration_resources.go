package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/containeroo/echo/internal/configuration"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// group reconciles a display name without changing the group's existing UUID or browser slug.
func (r configurationReconciler) group(ctx context.Context, v configuration.Group) error {
	current, err := resolveManaged(ctx, r.tx,
		`SELECT id,config_digest FROM groups WHERE $1::text = '' AND config_key=$2`,
		`SELECT id FROM groups WHERE $1::text = '' AND id=$2 AND config_key IS NULL`, "", v.Identity)
	if err != nil {
		return err
	}

	digest, err := configurationDigest(v.Spec)
	if err != nil {
		return err
	}

	if r.unchanged("group", current, digest) {
		r.groups[v.Name] = current.id
		return nil
	}

	created := current.id == ""
	id, err := r.saveGroup(ctx, current.id, v.Spec.Name)
	if err != nil {
		return err
	}

	r.groups[v.Name] = id

	return r.mark(ctx, `UPDATE groups SET config_key=$2,config_digest=$3 WHERE id=$1`, "group", id, v.Name, created, digest)
}

// saveGroup creates a group or updates its display name without changing its slug.
func (r configurationReconciler) saveGroup(ctx context.Context, id, name string) (string, error) {
	if id != "" {
		_, err := r.tx.Exec(ctx, `UPDATE groups SET name=$2 WHERE id=$1`, id, name)
		return id, err
	}

	slug, err := availableGroupSlug(ctx, r.tx, name)
	if err != nil {
		return "", err
	}

	err = r.tx.QueryRow(ctx, `INSERT INTO groups(name,slug) VALUES($1,$2) RETURNING id`, name, slug).Scan(&id)

	return id, err
}

// secret reconciles a named external credential binding without resolving or storing its plaintext.
func (r configurationReconciler) secret(ctx context.Context, v configuration.Secret) error {
	groupID := r.groups[v.Group]
	input, err := v.Spec.Input(v.Name)
	if err != nil {
		return err
	}

	digest, err := configurationDigest(v.Spec)
	if err != nil {
		return err
	}
	current, err := r.resolveSecret(ctx, groupID, v)
	if err != nil {
		return err
	}

	if r.unchanged("secret", current, digest) {
		return nil
	}

	created := current.id == ""
	id, err := r.saveSecret(ctx, groupID, current.id, input)
	if err != nil {
		return err
	}

	return r.mark(ctx, `UPDATE secrets SET config_key=$2,config_digest=$3 WHERE id=$1`, "secret", id, v.Name, created, digest)
}

// resolveSecret finds the scoped credential and checks explicit adoption before returning its identity.
func (r configurationReconciler) resolveSecret(ctx context.Context, groupID string, v configuration.Secret) (managedIdentity, error) {
	var current managedIdentity
	var key *string
	err := r.tx.QueryRow(ctx, `
SELECT id, config_key, config_digest
FROM secrets
WHERE group_id IS NOT DISTINCT FROM nullif($1,'') AND name=$2
`, groupID, v.Name).Scan(&current.id, &key, &current.digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return managedIdentity{}, nil
	}
	if err != nil {
		return managedIdentity{}, err
	}

	if key == nil && !v.Adopt {
		return managedIdentity{}, &configurationConflict{"secret already exists; explicit adopt: true required"}
	}
	if key != nil && *key != v.Name {
		return managedIdentity{}, &configurationConflict{"secret is managed under another key"}
	}

	return current, nil
}

// saveSecret encrypts the binding under its immutable identity and creates or updates the credential.
func (r configurationReconciler) saveSecret(ctx context.Context, groupID, id string, input secret.Input) (string, error) {
	created := id == ""
	if created {
		if err := r.tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
			return "", err
		}
	}

	sealed := r.store.cipher.Seal(nil, nil, []byte(input.Value), secretContext(id, groupID, input.Name, input.Source))
	if created {
		_, err := r.tx.Exec(ctx, `
INSERT INTO secrets(id,group_id,name,source,encrypted_value)
VALUES($1,nullif($2,''),$3,$4,$5)
`, id, groupID, input.Name, input.Source, sealed)
		return id, err
	}

	_, err := r.tx.Exec(ctx, `UPDATE secrets SET source=$2,encrypted_value=$3,updated_at=now() WHERE id=$1`, id, input.Source, sealed)

	return id, err
}

// receiver reuses the encrypted persistence and dependency synchronization used by ordinary edits.
func (r configurationReconciler) receiver(ctx context.Context, v configuration.Receiver) error {
	groupID := r.groups[v.Group]
	current, err := resolveManaged(ctx, r.tx,
		`SELECT id,config_digest FROM receivers WHERE group_id IS NOT DISTINCT FROM nullif($1,'') AND config_key=$2`,
		`SELECT id FROM receivers WHERE group_id IS NOT DISTINCT FROM nullif($1,'') AND id=$2 AND config_key IS NULL`, groupID, v.Identity)
	if err != nil {
		return err
	}

	digest, err := configurationDigest(v.Spec)
	if err != nil {
		return err
	}

	if r.unchanged("receiver", current, digest) {
		r.receivers[v.Group+"/"+v.Name] = current.id
		return nil
	}

	m := v.Spec.Record()
	m.ID = current.id
	created := m.ID == ""
	id, err := r.saveReceiver(ctx, groupID, m)
	if err != nil {
		return err
	}

	r.receivers[v.Group+"/"+v.Name] = id

	return r.mark(ctx, `UPDATE receivers SET config_key=$2,config_digest=$3 WHERE id=$1`, "receiver", id, v.Name, created, digest)
}

// saveReceiver delegates receiver creation or replacement to the existing encrypted write paths.
func (r configurationReconciler) saveReceiver(ctx context.Context, groupID string, m signal.Receiver) (string, error) {
	if m.ID != "" {
		return m.ID, r.store.updateReceiver(ctx, r.tx, groupID, m, "")
	}

	if err := r.tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&m.ID); err != nil {
		return "", err
	}

	return m.ID, r.store.createReceiver(ctx, r.tx, groupID, m, "")
}

// signal reconciles desired settings while preserving operational state and muted assignments.
func (r configurationReconciler) signal(ctx context.Context, v configuration.Signal) error {
	groupID := r.groups[v.Group]
	current, err := resolveManaged(ctx, r.tx,
		`SELECT id,config_digest FROM signals WHERE group_id=$1 AND config_key=$2`,
		`SELECT id FROM signals WHERE group_id=$1 AND id=$2 AND config_key IS NULL`, groupID, v.Identity)
	if err != nil {
		return err
	}

	m, err := v.Record()
	if err != nil {
		return err
	}
	m.ID = current.id
	m.Receivers, err = r.resolveReceiverAssignments(v)
	if err != nil {
		return err
	}

	// The desired fingerprint includes the resolved assignment IDs and the ping token digest.
	digest, err := configurationDigest(struct {
		// Spec contains the declared signal settings.
		Spec configuration.SignalSpec
		// Token captures rotations of the credential behind the binding.
		Token []byte
		// Receivers captures replacements of receivers under the same configuration keys.
		Receivers []string
	}{
		Spec:      v.Spec,
		Token:     v.TokenDigest,
		Receivers: m.Receivers,
	})
	if err != nil {
		return err
	}

	if r.unchanged("signal", current, digest) {
		return nil
	}

	created := m.ID == ""
	id, err := r.saveSignal(ctx, groupID, m)
	if err != nil {
		return err
	}

	return r.mark(ctx, `UPDATE signals SET config_key=$2,config_digest=$3 WHERE id=$1`, "signal", id, v.Name, created, digest)
}

// resolveReceiverAssignments translates configuration keys to immutable receiver IDs.
func (r configurationReconciler) resolveReceiverAssignments(v configuration.Signal) ([]string, error) {
	var ids []string
	for _, ref := range v.Spec.Receivers {
		scope, key := configuration.ReceiverReference(v.Group, ref)
		id := r.receivers[scope+"/"+key]
		if id == "" {
			return nil, &configurationConflict{"receiver reference was not resolved"}
		}

		ids = append(ids, id)
	}

	return ids, nil
}

// saveSignal writes the desired settings while preserving existing operational state.
func (r configurationReconciler) saveSignal(ctx context.Context, groupID string, m signal.Record) (string, error) {
	scheduleChanged := m.ID == ""
	if m.ID != "" {
		changed, err := prepareConfiguredSignal(ctx, r.tx, groupID, &m)
		if err != nil {
			return "", err
		}
		scheduleChanged = changed
	}

	id, baseline, secured, err := writeSignal(ctx, r.tx, groupID, m)
	if err != nil {
		return "", signalSaveError(err)
	}
	if m.Secure && !secured {
		return "", &configurationConflict{"secured signal requires a ping credential"}
	}

	if scheduleChanged {
		if err := updateCronDue(ctx, r.tx, id, m.Schedule, baseline); err != nil {
			return "", err
		}
	}

	if err := replaceReceiverAssignments(ctx, r.tx, id, m); err != nil {
		return "", err
	}

	return id, nil
}

// prepareConfiguredSignal locks the signal and preserves muted assignments and unchanged schedule deadlines.
func prepareConfiguredSignal(ctx context.Context, tx pgx.Tx, groupID string, m *signal.Record) (bool, error) {
	if err := lockSignal(ctx, tx, groupID, m.ID); err != nil {
		return false, err
	}

	var changed bool
	var disabled []string
	err := tx.QueryRow(ctx, `
SELECT (expected_every_ns, grace_period_ns, cron, timezone) IS DISTINCT FROM ($2::bigint,$3::bigint,$4::text,$5::text),
       ARRAY(SELECT receiver_id FROM signal_receivers WHERE signal_id=$1 AND NOT enabled)
FROM signals WHERE id=$1
`, m.ID, m.ExpectedEvery.Nanoseconds(), m.GracePeriod.Nanoseconds(), m.Cron, m.Timezone).Scan(&changed, &disabled)
	if err != nil {
		return false, err
	}

	for _, id := range disabled {
		if slices.Contains(m.Receivers, id) {
			m.DisabledReceivers = append(m.DisabledReceivers, id)
		}
	}

	m.StartImmediately = false // Arming is a creation option, never a recurring operational action.

	return changed, nil
}
