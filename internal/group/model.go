// Package group defines Echo's organization and resource access policies.
package group

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrForbidden indicates that the current user lacks the required permission.
var ErrForbidden = errors.New("group access denied")

// ErrManaged indicates a resource whose configuration is controlled by deployment YAML.
var ErrManaged = fmt.Errorf("resource is managed by configuration: %w", ErrForbidden)

// ErrInvalid indicates an invalid group operation.
var ErrInvalid = errors.New("invalid group operation")

// ErrNotFound indicates a group that is absent or not visible.
var ErrNotFound = errors.New("group not found")

// maxNameLength bounds group display names in bytes.
const maxNameLength = 128

// ValidName reports whether a group display name is nonblank and within the byte limit.
func ValidName(name string) bool {
	return strings.TrimSpace(name) != "" && len(name) <= maxNameLength
}

// Role describes a user's permission within one group.
type Role string

const (
	// Viewer grants read-only access to group resources.
	Viewer Role = "viewer"
	// Member grants signal and receiver management.
	Member Role = "member"
	// Manager additionally grants group membership and settings management.
	Manager Role = "manager"
)

// Allows reports whether the role includes the requested permission.
func (r Role) Allows(required Role) bool {
	switch required {
	case Viewer:
		return r == Viewer || r == Member || r == Manager
	case Member:
		return r == Member || r == Manager
	case Manager:
		return r == Manager
	default:
		return false
	}
}

// Group identifies an organizational resource boundary.
type Group struct {
	// ID is the immutable group identifier.
	ID string
	// Name is the editable display label.
	Name string
	// Slug is the unique human-readable group route identifier.
	Slug string
	// Role is the current actor's effective group role.
	Role Role
	// Managed reports whether deployment YAML owns group configuration.
	Managed bool
	// Icon is the selected symbol ID or custom image marker.
	Icon string `json:"-"`
	// IconColor overrides the symbol color.
	IconColor string `json:"-"`
}

// Membership describes one user assigned to a group.
type Membership struct {
	// Username identifies the account in the directory.
	Username string
	// Role is the account's group permission.
	Role Role
	// DisplayName is the optional effective human-readable account name.
	DisplayName string
}

// Scope identifies the authenticated actor and explicit resource scope of a request.
type Scope struct {
	// Actor is the verified account name, not a submitted form field.
	Actor string
	// GroupID selects one group; empty selects all accessible groups for reads.
	GroupID string
	// GroupSlug is the authorized group route identifier, if resolved.
	GroupSlug string
	// Global selects instance-owned receivers instead of group receivers.
	Global bool
}

// scopeKey isolates request scope values from other context keys.
type scopeKey struct{}

// WithScope attaches the verified resource scope to a repository operation.
func WithScope(ctx context.Context, scope Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

// FromContext returns the request scope, or an empty unauthorized scope.
func FromContext(ctx context.Context) Scope {
	scope, _ := ctx.Value(scopeKey{}).(Scope)
	return scope
}

// Repository provides group administration and authorization against persisted memberships.
type Repository interface {
	Authorizer
	// Groups lists groups visible to the principal.
	Groups(context.Context, string) ([]Group, error)
	// Group reads one visible group.
	Group(context.Context, string, string) (Group, error)
	// SaveGroup creates or updates the name and optional icon atomically.
	SaveGroup(context.Context, string, string, string, *Icon) (string, error)
	// GroupIcon reads the uploaded image for an authorized browser account.
	GroupIcon(context.Context, string) ([]byte, string, error)
	// CreateGroup creates a group and returns its immutable identifier.
	CreateGroup(context.Context, string, string) (string, error)
	// GroupByPath resolves a visible group by slug or UUID.
	GroupByPath(context.Context, string, string) (Group, error)
	// RenameGroup changes only the display name.
	RenameGroup(context.Context, string, string, string) error
	DeleteGroup(context.Context, string, string) error
	Members(context.Context, string, string) ([]Membership, error)
	SetMembership(context.Context, string, string, string, Role) error
}

// Authorizer resolves live group and instance permissions.
type Authorizer interface {
	// IsAdministrator checks current instance privileges.
	IsAdministrator(context.Context, string) (bool, error)
	// GroupRole checks the principal's current role in the selected group.
	GroupRole(context.Context, string, string) (Role, error)
}
