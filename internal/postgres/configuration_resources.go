package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/configuration"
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
	id, err := persistGroup(ctx, r.tx, current.id, v.Spec.Name)
	if err != nil {
		return err
	}

	r.groups[v.Name] = id

	return r.mark(ctx, `UPDATE groups SET config_key=$2,config_digest=$3 WHERE id=$1`, "group", id, v.Name, created, digest)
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
	id, err := r.store.persistSecret(ctx, r.tx, groupID, current.id, input)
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
	id, err := r.store.persistReceiver(ctx, r.tx, groupID, m, "")
	if err != nil {
		return err
	}

	r.receivers[v.Group+"/"+v.Name] = id

	return r.mark(ctx, `UPDATE receivers SET config_key=$2,config_digest=$3 WHERE id=$1`, "receiver", id, v.Name, created, digest)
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
	id, err := persistSignal(ctx, r.tx, groupID, m, signalReconcile)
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
