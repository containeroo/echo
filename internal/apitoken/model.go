// Package apitoken defines persistent machine credentials and request principals.
package apitoken

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/containeroo/echo/internal/security"
)

const (
	// maxNameLength bounds token names in bytes.
	maxNameLength = 128
	// maxDescriptionLength bounds token descriptions in bytes.
	maxDescriptionLength = 512
	// encodedTokenLength is the length of a base64url-encoded 32-byte credential without padding.
	encodedTokenLength = 43
)

// Kind identifies credential ownership or the administrator management selection.
type Kind string

const (
	// Personal identifies a user-owned token.
	Personal Kind = "user"
	// Group identifies a group-owned token independent of its creator.
	Group Kind = "group"
	// Instance identifies an instance-owned token.
	Instance Kind = "instance"
	// AllKinds selects all token owners for administrator oversight; it is not a valid credential owner.
	AllKinds Kind = "all"
	// prefix separates API credentials from other bearer credentials.
	prefix = "echo_"
)

var (
	// ErrInvalid indicates invalid token metadata.
	ErrInvalid = errors.New("invalid API token configuration")
	// ErrCredentials indicates a missing, expired or revoked credential.
	ErrCredentials = errors.New("invalid API credentials")
	// ErrNotFound indicates a token outside the management scope.
	ErrNotFound = errors.New("API token not found")
)

// Principal identifies an authenticated request without representing machine identities as users.
type Principal struct {
	// TokenID is empty for browser-authenticated users.
	TokenID string
	// Kind identifies the token owner type.
	Kind Kind
	// Username identifies a browser user or the current personal token owner.
	Username string
	// GroupID identifies the owning group for group tokens.
	GroupID string
	// ReadOnly limits the token to read operations.
	ReadOnly bool
	// AllGroups permits a personal token to follow current memberships.
	AllGroups bool
}

// Entry contains token metadata only, never the credential or its digest.
type Entry struct {
	// ID is the public token identifier.
	ID string
	// Kind identifies the owner type.
	Kind Kind
	// Username identifies the personal owner, when applicable.
	Username string
	// GroupID identifies the group owner, when applicable.
	GroupID string
	// GroupName displays the owning group for administrative oversight.
	GroupName string
	// Name is the display label.
	Name string
	// Description describes the automation using the token.
	Description string
	// ReadOnly prohibits mutations.
	ReadOnly bool
	// AllGroups permits current and future accessible groups.
	AllGroups bool
	// GroupIDs lists explicitly selected groups for a personal token.
	GroupIDs []string
	// CreatedBy identifies the creator for audit purposes.
	CreatedBy string
	// CreatedAt records creation time.
	CreatedAt time.Time
	// ExpiresAt optionally limits the credential lifetime.
	ExpiresAt *time.Time
	// LastUsedAt records the last observed authentication, throttled for writes.
	LastUsedAt *time.Time
}

// Input describes token creation without accepting a caller-supplied credential.
type Input struct {
	// Kind selects the ownership boundary.
	Kind Kind
	// GroupID identifies the owner of a group token.
	GroupID string
	// Name is the display label.
	Name string
	// Description is optional documentation.
	Description string
	// ReadOnly prohibits mutations.
	ReadOnly bool
	// AllGroups selects all accessible groups for a personal token.
	AllGroups bool
	// GroupIDs selects explicit groups for a personal token.
	GroupIDs []string
	// ExpiresAt is nil for non-expiring tokens.
	ExpiresAt *time.Time
}

// Validate checks metadata and ownership invariants before persistence.
func (i Input) Validate(now time.Time) error {
	if !i.validMetadata() || !i.validExpiration(now) {
		return ErrInvalid
	}
	if !i.validOwnerScope() {
		return ErrInvalid
	}
	return nil
}

// validOwnerScope checks the group selection allowed by each token ownership kind.
func (i Input) validOwnerScope() bool {
	switch i.Kind {
	case Personal:
		// A personal token must choose either all groups or an explicit nonempty selection.
		return i.GroupID == "" && i.AllGroups != (len(i.GroupIDs) > 0)
	case Group:
		return i.GroupID != "" && !i.hasPersonalGroupScope()
	case Instance:
		return i.GroupID == "" && !i.hasPersonalGroupScope()
	default:
		return false
	}
}

// Generate creates a random opaque API token and its SHA-256 digest.
func Generate() (token string, digest []byte, err error) {
	value, err := security.Generate()
	if err != nil {
		return "", nil, err
	}
	token = prefix + value

	return token, security.Digest(token), nil
}

// DigestBearer validates a single API bearer header before hashing it.
func DigestBearer(headers []string) ([]byte, error) {
	value := security.Bearer(headers)
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+encodedTokenLength {
		return nil, ErrCredentials
	}

	return security.Digest(value), nil
}

// Repository exposes machine authentication and browser-owned token management.
type Repository interface {
	AuthenticateToken(context.Context, []byte) (Principal, error)
	CreateToken(context.Context, string, Input) (entry Entry, token string, err error)
	Tokens(context.Context, string, Kind, string) ([]Entry, error)
	RevokeToken(context.Context, string, Kind, string, string) error
}

// principalKey isolates verified request identities from other context values.
type principalKey struct{}

// WithPrincipal attaches an authenticated identity to a request context.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the principal, or an empty identity for browser operations without an API principal.
func FromContext(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}

// Expired reports whether a token is no longer usable because of its lifetime.
func (e Entry) Expired() bool { return e.ExpiresAt != nil && !e.ExpiresAt.After(time.Now()) }

// validMetadata checks the token name and description limits.
func (i Input) validMetadata() bool {
	return strings.TrimSpace(i.Name) != "" &&
		len(i.Name) <= maxNameLength &&
		len(i.Description) <= maxDescriptionLength
}

// validExpiration accepts non-expiring tokens and future expiration times.
func (i Input) validExpiration(now time.Time) bool {
	return i.ExpiresAt == nil || i.ExpiresAt.After(now)
}

// hasPersonalGroupScope reports whether personal-token group selection was supplied.
func (i Input) hasPersonalGroupScope() bool {
	return i.AllGroups || len(i.GroupIDs) > 0
}
