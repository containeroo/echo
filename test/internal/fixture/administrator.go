package fixture

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"

	"github.com/containeroo/appkit/auth/local"
	"github.com/containeroo/echo/internal/accounts"
)

// administratorStore exposes only the bootstrap operations needed by the seed command.
type administratorStore interface {
	// SetupRequired reports whether the account directory is empty.
	SetupRequired(context.Context) (bool, error)
	// CreateInitialAdministrator persists the first local account and its password hash.
	CreateInitialAdministrator(context.Context, string, string) error
}

// EnsureAdministrator creates and prints a random password only when the database is uninitialized.
func EnsureAdministrator(ctx context.Context, store administratorStore, output io.Writer) error {
	required, err := store.SetupRequired(ctx)
	if err != nil {
		return err
	}

	if !required {
		fmt.Fprintln(output, "Existing accounts preserved; use your usual login.") // nolint:errcheck
		return nil
	}

	password, err := randomPassword()
	if err != nil {
		return err
	}

	if err := accounts.ValidateCredentials("admin", password); err != nil {
		return err
	}

	hash, err := local.HashPassword(password)
	if err != nil {
		return err
	}

	if err := store.CreateInitialAdministrator(ctx, "admin", hash); err != nil {
		return err
	}

	fmt.Fprintf(output, "Created local administrator\nUsername: admin\nPassword: %s\n", password) // nolint:errcheck

	return nil
}

// randomPassword generates a short URL-safe password with 96 bits of entropy.
func randomPassword() (string, error) {
	var raw [12]byte

	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}
