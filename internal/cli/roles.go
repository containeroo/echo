package cli

import (
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"

	"github.com/containeroo/echo/internal/role"
)

// registerRoleFlags binds the runtime role list and validates the complete selection.
func registerRoleFlags(tf *tinyflags.FlagSet, roles *role.Set) {
	defaults := []role.Name{
		role.Server,
		role.Ingestion,
		role.Scheduler,
		role.Dispatcher,
		role.Maintenance,
	}
	allowed := append(defaults, role.Status)

	tinyflags.EnumSliceVar(
		tf, (*[]role.Name)(roles), "roles", defaults,
		"Runtime roles (comma-separated or repeated)", allowed...,
	).
		Section(appkitconfig.SectionServer).
		Delimiter(",").
		TrimSpace().
		ValidateAll(tinyflags.AllOf(
			tinyflags.MinItems[role.Name](1),
			tinyflags.Unique[role.Name](),
		))
}
