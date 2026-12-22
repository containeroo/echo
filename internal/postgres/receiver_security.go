package postgres

import (
	"context"
	"errors"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/secret"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
)

// SaveReceiver persists a receiver and returns its immutable identifier.
func (s *Store) SaveReceiver(ctx context.Context, r signal.Receiver) (string, error) {
	if err := signal.ValidateReceiverPreferences(r, s.icons); err != nil {
		return "", err
	}

	contentType, err := normalizeReceiverIcon(&r)
	if err != nil {
		return "", err
	}

	var saved string
	scope := group.FromContext(ctx)
	err = s.organizationWrite(ctx, scope.Actor, func(tx pgx.Tx) error {
		if err := authorizeReceiverSave(ctx, tx, scope, r.ID); err != nil {
			return err
		}

		var err error
		saved, err = s.persistReceiver(ctx, tx, scope.GroupID, r, contentType)
		return err
	})
	if err != nil {
		return "", err
	}

	return saved, nil
}

// normalizeReceiverIcon validates uploaded artwork and preserves the nil value used for existing icons.
func normalizeReceiverIcon(r *signal.Receiver) (string, error) {
	if len(r.IconData) == 0 {
		r.IconData = nil
		return "", nil
	}

	data, kind, err := icon.Normalize(r.IconData)
	if err != nil {
		return "", signal.InvalidField("icon_data", err.Error())
	}

	r.IconData = data
	return kind, nil
}

// authorizeReceiverSave verifies write access and rejects edits to configuration-managed receivers.
func authorizeReceiverSave(ctx context.Context, tx pgx.Tx, scope group.Scope, id string) error {
	if err := authorizeReceiverWrite(ctx, tx, scope); err != nil {
		return err
	}
	if id == "" {
		return nil
	}

	return unmanagedReceiver(ctx, tx, scope.GroupID, id)
}

// persistReceiver selects the shared encrypted write path after caller-specific authorization.
func (s *Store) persistReceiver(ctx context.Context, tx pgx.Tx, groupID string, r signal.Receiver, contentType string) (string, error) {
	if r.ID != "" {
		return r.ID, s.updateReceiver(ctx, tx, groupID, r, contentType)
	}

	if err := checkGroupQuota(ctx, tx, groupID, s.quotas.Receivers, receiverQuotaSQL); err != nil {
		return "", err
	}
	if err := tx.QueryRow(ctx, `
SELECT gen_random_uuid()::text
`).Scan(&r.ID); err != nil {
		return "", err
	}
	return r.ID, s.createReceiver(ctx, tx, groupID, r, contentType)
}

// createReceiver encrypts settings with the previously generated receiver identity.
func (s *Store) createReceiver(ctx context.Context, tx pgx.Tx, groupID string, r signal.Receiver, contentType string) error {
	slug, err := availableResourceSlug(ctx, tx, receiverSlugQuery, groupID, group.SlugFromName(r.Name, "receiver"), true)
	if err != nil {
		return err
	}
	sealed, err := s.sealReceiver(r)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
INSERT INTO receivers (
    id,
    group_id,
    name,
    description,
    kind,
    encrypted_settings,
    icon,
    skip_missing,
    skip_restored,
    icon_content,
    icon_content_type,
    slug
)
VALUES ($1, nullif($2, ''), $3, $4, $5, $6, $7, $8, $9, $10, nullif($11, ''), $12)
`,
		r.ID,
		groupID,
		r.Name,
		r.Description,
		r.Kind,
		sealed,
		r.Icon,
		r.SkipMissing,
		r.SkipRestored,
		r.IconData,
		contentType,
		slug,
	)
	if err != nil {
		return err
	}
	return syncReceiverSecrets(ctx, tx, groupID, r)
}

// updateReceiver prepares and persists a locked receiver update in the caller's transaction.
func (s *Store) updateReceiver(ctx context.Context, tx pgx.Tx, groupID string, r signal.Receiver, contentType string) error {
	if err := s.prepareReceiverUpdate(ctx, tx, groupID, &r); err != nil {
		return err
	}

	sealed, err := s.sealReceiver(r)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
UPDATE receivers
SET name = $2,
    description = $3,
    encrypted_settings = $4,
    icon = $5,
    skip_missing = $6,
    skip_restored = $7,
    icon_content = CASE WHEN $5 = 'custom' AND $8::bytea IS NULL THEN icon_content ELSE $8 END,
    icon_content_type = CASE WHEN $5 = 'custom' AND $8::bytea IS NULL THEN icon_content_type ELSE nullif($9, '') END
WHERE id = $1
`,
		r.ID,
		r.Name,
		r.Description,
		sealed,
		r.Icon,
		r.SkipMissing,
		r.SkipRestored,
		r.IconData,
		contentType,
	)
	if err != nil {
		return err
	}
	return syncReceiverSecrets(ctx, tx, groupID, r)
}

// prepareReceiverUpdate locks the scoped receiver, checks update constraints and retains its signing key if requested.
func (s *Store) prepareReceiverUpdate(ctx context.Context, tx pgx.Tx, groupID string, r *signal.Receiver) error {
	previous := signal.Receiver{ID: r.ID}
	var sealed []byte
	err := tx.QueryRow(ctx, `
SELECT kind, encrypted_settings, icon
FROM receivers
WHERE id = $1 AND group_id IS NOT DISTINCT FROM nullif($2, '')
FOR UPDATE
`, r.ID, groupID).Scan(&previous.Kind, &sealed, &previous.Icon)
	if errors.Is(err, pgx.ErrNoRows) {
		return signal.ErrUnknown
	}
	if err != nil {
		return err
	}
	if r.Icon == icon.Custom && len(r.IconData) == 0 && previous.Icon != icon.Custom {
		return signal.InvalidField("icon_data", "Choose an image to upload.")
	}
	if r.Kind != previous.Kind {
		return signal.InvalidField("kind", "An existing receiver cannot change type.")
	}

	if r.Kind == signal.ReceiverWebhook && r.KeepSigningKey {
		return s.preserveReceiverSigningKey(r, previous, sealed)
	}
	return nil
}

// preserveReceiverSigningKey decrypts the locked settings only when the previous key is requested.
func (s *Store) preserveReceiverSigningKey(r *signal.Receiver, previous signal.Receiver, sealed []byte) error {
	if err := s.openReceiver(&previous, sealed); err != nil {
		return err
	}
	if previous.Settings.SigningKey == "" {
		return signal.InvalidField("signing_key", "No existing signing key to keep.")
	}
	r.Settings.SigningKey = previous.Settings.SigningKey
	return nil
}

// ReceiverForTest resolves a saved receiver and its scoped credentials in one read-only snapshot.
func (s *Store) ReceiverForTest(ctx context.Context, id string) (signal.Receiver, error) {
	var receiver signal.Receiver
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		saved, err := s.receiver(ctx, tx, id, false)
		if err != nil {
			return err
		}

		resolved, _, err := s.resolveReceiverSecrets(ctx, tx, saved)
		if err != nil {
			return secret.ErrUnavailable
		}
		receiver = resolved
		return nil
	})
	if err != nil {
		return signal.Receiver{}, err
	}
	return receiver, nil
}
