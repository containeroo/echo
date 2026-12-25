package stack

import "github.com/containeroo/echo/test/benchmark/internal/config"

// replicaRole describes the runtime roles assigned to a process.
type replicaRole string

const (
	// combinedRole enables every runtime role.
	combinedRole replicaRole = "server,ingestion,scheduler,dispatcher,maintenance"
	// ingestionRole accepts measured requests.
	ingestionRole replicaRole = "ingestion"
	// serverRole serves the application API and UI.
	serverRole replicaRole = "server"
	// backgroundRole runs asynchronous workers.
	backgroundRole replicaRole = "scheduler,dispatcher,maintenance"
)

// replicaSpec describes one process before any Docker resources are allocated.
type replicaSpec struct {
	// number is the one-based process index.
	number int
	// role determines the runtime responsibilities.
	role replicaRole
	// profile enables the private profiling listener.
	profile bool
}

// acceptsLoad reports whether the replica participates in measured ingestion.
func (r replicaSpec) acceptsLoad() bool {
	return r.role == combinedRole || r.role == ingestionRole
}

// replicaPlan resolves the validated deployment into ordered process specifications.
func (h *Stack) replicaPlan() []replicaSpec {
	plan := make([]replicaSpec, 0, h.settings.Replicas)
	for number := 1; number <= h.settings.Replicas; number++ {
		plan = append(plan, replicaSpec{number: number, role: h.role(number), profile: number == 1 && h.settings.Profile != config.ProfileOff})
	}
	return plan
}

// role resolves the runtime role for a one-based replica index.
func (h *Stack) role(number int) replicaRole {
	if h.settings.Layout == config.LayoutCombined {
		return combinedRole
	}
	switch number {
	case h.settings.Replicas - 1:
		return serverRole
	case h.settings.Replicas:
		return backgroundRole
	default:
		return ingestionRole
	}
}
