package accounts

import (
	"errors"
	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/echo/internal/group"
)

var (
	// ErrNotFound indicates that an account or session is absent or unavailable.
	ErrNotFound = errors.New("record not found")
	// ErrSetupComplete means the initial administrator already exists.
	ErrSetupComplete = errors.New("initial setup is already complete")
	// ErrUsernameTaken indicates that a local sign-in name is already registered.
	ErrUsernameTaken = errors.New("username is already registered")
	// ErrAccountUnavailable indicates that the target account cannot be modified.
	ErrAccountUnavailable = errors.New("administrator account unavailable")
	// ErrInvalidLocalInput describes rejected setup or account-management input.
	ErrInvalidLocalInput = errors.New("invalid local administrator input")
)

// accountOperationError turns an unavailable persistence record into an account conflict.
func accountOperationError(err error) error {
	if errors.Is(err, group.ErrForbidden) {
		return appkitauth.ErrForbidden
	}
	if errors.Is(err, ErrNotFound) {
		return ErrAccountUnavailable
	}
	return err
}
