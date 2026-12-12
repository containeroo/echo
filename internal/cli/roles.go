package cli

import (
	appkitconfig "github.com/containeroo/appkit/config"
	"github.com/containeroo/tinyflags"
)

// Role identifies an independently deployable runtime component.
type Role string

const (
	// RoleServer serves the browser UI and REST API.
	RoleServer Role = "server"
	// RoleIngestion accepts signal reports.
	RoleIngestion Role = "ingestion"
	// RoleScheduler processes monitoring deadlines.
	RoleScheduler Role = "scheduler"
	// RoleDispatcher delivers queued notifications.
	RoleDispatcher Role = "dispatcher"
	// RoleMaintenance performs periodic housekeeping.
	RoleMaintenance Role = "maintenance"
)

// registerRoleFlags binds the runtime role list and validates the complete selection.
func registerRoleFlags(tf *tinyflags.FlagSet, roles *[]Role) {
	defaults := []Role{
		RoleServer,
		RoleIngestion,
		RoleScheduler,
		RoleDispatcher,
		RoleMaintenance,
	}
	tinyflags.EnumSliceVar(tf, roles, "roles", defaults, "Runtime roles (comma-separated or repeated)", defaults...).
		Section(appkitconfig.SectionServer).
		Delimiter(",").
		TrimSpace().
		ValidateAll(tinyflags.AllOf(
			tinyflags.MinItems[Role](1),
			tinyflags.Unique[Role](),
		))
}
