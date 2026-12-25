package stack

import (
	"strconv"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/internal/profile/protocol"
)

// dockerArguments holds Docker run options in command-line order.
type dockerArguments []string

// newDockerArguments starts a detached container on the fixture network.
func newDockerArguments(name, network string) dockerArguments {
	return dockerArguments{"run", "--detach", "--name", name, "--network", network}
}

// option omits optional limits when Docker should use its defaults.
func (args *dockerArguments) option(name, value string) {
	if value == "" {
		return
	}

	*args = append(*args, name, value)
}

// publish binds a container port to an ephemeral loopback port.
func (args *dockerArguments) publish(port int) {
	args.option("--publish", "127.0.0.1::"+strconv.Itoa(port))
}

// env passes one environment assignment as a single argument.
func (args *dockerArguments) env(name, value string) {
	*args = append(*args, "--env", name+"="+value)
}

// envInt forwards a decimal setting, including explicit zero values.
func (args *dockerArguments) envInt(name string, value int) {
	args.env(name, strconv.Itoa(value))
}

// envDuration forwards a Go duration to Echo.
func (args *dockerArguments) envDuration(name string, value time.Duration) {
	args.env(name, value.String())
}

// enableProfiling exposes the authenticated profiling listener on the selected replica.
func (args *dockerArguments) enableProfiling(mode protocol.Mode, token string) {
	args.publish(6060)
	args.env("ECHO_PROFILE__LISTEN_ADDRESS", "0.0.0.0:6060")
	args.env("ECHO_PROFILE__MODE", string(mode))
	args.env("ECHO_PROFILE__TOKEN", token)
}

// configureDatabase divides the fixture pool budget evenly across processes.
func (args *dockerArguments) configureDatabase(s config.Harness) {
	args.env("ECHO__DATABASE_URL", "postgres://postgres:test@postgres:5432/postgres?sslmode=disable")
	args.envInt("ECHO__DATABASE_MAX_CONNS", s.Connections/s.Replicas)
}

// configureMaintenance keeps cleanup outside the measurement unless count pruning is requested.
func (args *dockerArguments) configureMaintenance(s config.Harness) {
	interval := "8760h"
	if s.PingLimit > 0 {
		interval = "1m"
	}

	args.env("ECHO__MAINTENANCE_INTERVAL", interval)
	// Isolate the requested ping and age policies from unrelated count sweeps.
	args.envInt("ECHO__EVENT_HISTORY_LIMIT", 0)
	args.envInt("ECHO__NOTIFICATION_HISTORY_LIMIT", 0)
	args.envInt("ECHO__RUN_HISTORY_LIMIT", 0)
	args.envInt("ECHO__PAUSE_HISTORY_LIMIT", 0)
	args.envInt("ECHO__PING_HISTORY_LIMIT", s.PingLimit)
}

// configureIngestion forwards the batching settings to each replica.
func (args *dockerArguments) configureIngestion(s config.Harness) {
	args.envInt("ECHO__INGESTION_BATCH_SIZE", s.BatchSize)
	args.envDuration("ECHO__INGESTION_BATCH_DELAY", s.BatchDelay)
	args.envInt("ECHO__INGESTION_WORKERS", s.Workers)
	args.envInt("ECHO__INGESTION_QUEUE_SIZE", s.QueueSize)
}

// replicaArguments applies limits and Echo settings before the Docker image name.
func (h *Stack) replicaArguments(app string, role replicaRole, token, key string, profile bool) []string {
	args := newDockerArguments(app, h.Name)
	args.option("--cpus", h.settings.CPUs)
	args.option("--memory", h.settings.Memory)

	if profile {
		args.enableProfiling(h.settings.Profile, h.ProfileToken)
	}

	args.publish(8082)
	args.publish(8081)
	args.configureDatabase(h.settings)
	args.env("ECHO__SETUP_TOKEN", token)
	args.env("ECHO__RECEIVER_ENCRYPTION_KEY", key)
	args.env("ECHO__METRICS", "true")

	args.configureMaintenance(h.settings)
	args.configureIngestion(h.settings)
	args.envInt("ECHO__SCHEDULER_BATCH_SIZE", h.settings.SchedulerBatchSize)
	args.env("ECHO__ROLES", string(role))

	return append(args, h.image)
}
