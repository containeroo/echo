package auth

import (
	"context"
	"time"

	"github.com/containeroo/echo/internal/accounts"
)

// Repository supplies persistence for browser authentication and account-service wiring.
type Repository interface {
	accounts.Repository
	SetupRequired(context.Context) (bool, error)
	CreateInitialAdministrator(context.Context, string, string) error
	CreateSession(context.Context, string, accounts.User, time.Time) error
	LookupSession(context.Context, string) (accounts.User, error)
	RevokeSession(context.Context, string) error
}
