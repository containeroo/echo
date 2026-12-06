package postgres

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/containeroo/echo/internal/signal"
)

// receiverEncryptionKeyBytes is the required AES-256 key size.
const receiverEncryptionKeyBytes = 32

// receiverCipher constructs the AES-256-GCM cipher from an encoded encryption key.
func receiverCipher(encoded string) (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("receiver encryption key must be 32 base64-encoded bytes")
	}

	if len(key) != receiverEncryptionKeyBytes {
		return nil, errors.New("receiver encryption key must be 32 base64-encoded bytes")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	return cipher.NewGCMWithRandomNonce(block)
}

// receiverContext binds encrypted settings to a receiver ID and type.
func receiverContext(r signal.Receiver) []byte {
	return []byte("receiver\x00" + r.ID + "\x00" + string(r.Kind))
}

// sealReceiver encrypts receiver settings with authenticated associated data.
func (s *Store) sealReceiver(r signal.Receiver) ([]byte, error) {
	payload, err := json.Marshal(r.Settings)
	if err != nil {
		return nil, err
	}

	return s.cipher.Seal(nil, nil, payload, receiverContext(r)), nil // GCM generates and prepends its own nonce
}

// openReceiver authenticates and decodes a receiver's persisted settings.
func (s *Store) openReceiver(r *signal.Receiver, sealed []byte) error {
	if len(sealed) < s.cipher.Overhead() {
		return errors.New("invalid encrypted receiver settings")
	}

	payload, err := s.cipher.Open(nil, nil, sealed, receiverContext(*r))
	if err != nil {
		return errors.New("cannot authenticate receiver settings")
	}

	return json.Unmarshal(payload, &r.Settings)
}

// verifyReceiverKey binds every replica to the key used when the schema was upgraded.
func (s *Store) verifyReceiverKey(ctx context.Context, tx pgx.Tx) error {
	// contextLabel separates the key verifier from receiver payloads.
	const contextLabel = "echo receiver key check"
	var check []byte
	err := tx.QueryRow(ctx, `
SELECT verifier
FROM receiver_key
WHERE singleton
`).Scan(&check)
	if errors.Is(err, pgx.ErrNoRows) {
		check = s.cipher.Seal(nil, nil, nil, []byte(contextLabel)) // an empty payload is enough to verify the key
		_, err = tx.Exec(ctx, `
INSERT INTO receiver_key (singleton, verifier)
VALUES (true, $1)
`, check)
		return err
	}

	if err != nil {
		return err
	}

	if len(check) == s.cipher.Overhead() {
		if _, err := s.cipher.Open(nil, nil, check, []byte(contextLabel)); err == nil {
			return nil
		}
	}
	return errors.New("receiver encryption key does not match this database")
}
