package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/app"
	"github.com/containeroo/echo/web"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("help prints usage to stdout", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		err := app.Run(t.Context(), []string{"--help"}, web.Assets, "test", &stdout, &stderr)
		require.NoError(t, err)

		assert.Contains(t, stdout.String(), "--roles")
		assert.Contains(t, stdout.String(), "--database-url")
		assert.Empty(t, stderr.String())
	})

	t.Run("version prints the supplied build version to stdout", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		err := app.Run(t.Context(), []string{"--version"}, web.Assets, "v1.2.3-test", &stdout, &stderr)
		require.NoError(t, err)

		assert.Contains(t, stdout.String(), "v1.2.3-test")
		assert.Empty(t, stderr.String())
	})

	t.Run("unknown flag reports the error on stderr", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		err := app.Run(t.Context(), []string{"--unknown-option"}, web.Assets, "test", &stdout, &stderr)
		require.ErrorContains(t, err, "unknown-option")

		assert.Empty(t, stdout.String())
		assert.Equal(t, err.Error()+"\n", stderr.String())
	})

	t.Run("invalid worker count fails before startup", func(t *testing.T) {
		t.Parallel()
		args := []string{
			"--database-url", "postgres://localhost/echo",
			"--receiver-encryption-key", "0123456789abcdef0123456789abcdef",
			"--delivery-workers", "0",
		}
		var stdout, stderr bytes.Buffer
		err := app.Run(t.Context(), args, web.Assets, "test", &stdout, &stderr)
		require.ErrorContains(t, err, "delivery-workers")

		assert.Empty(t, stdout.String())
		assert.Equal(t, err.Error()+"\n", stderr.String())
	})
}

func TestDistributedRoles(t *testing.T) {
	databaseURL := os.Getenv("ECHO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set ECHO_TEST_DATABASE_URL to test distributed roles")
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	db, isolatedURL := roleDatabase(t, ctx, databaseURL)

	server := &roleProcess{roles: "server"}
	ingestion := &roleProcess{roles: "ingestion"}
	scheduler := &roleProcess{roles: "scheduler"}
	dispatcher := &roleProcess{roles: "dispatcher"}
	maintenance := &roleProcess{roles: "maintenance"}
	combined := &roleProcess{roles: "server,ingestion,scheduler,dispatcher,maintenance"}

	processes := []*roleProcess{server, ingestion, scheduler, dispatcher, maintenance, combined}
	reserveRoleAddresses(t, processes)
	for _, process := range processes {
		process.start(t, ctx, isolatedURL)
	}

	client := &http.Client{
		Timeout: time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defer client.CloseIdleConnections()
	waitForRoleReadiness(t, ctx, client, processes)

	signalID := seedRoleSignal(t, ctx, db)
	pingPath := "/ping/" + signalID

	t.Run("ingestion persists an acknowledged ping", func(t *testing.T) {
		status, _, err := roleRequest(ctx, client, http.MethodPost, ingestion.ingestionAddr, pingPath)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, status)

		var lastPing *time.Time
		err = db.QueryRow(ctx, `
SELECT last_ping
FROM signal_state
WHERE id = $1
`, signalID).Scan(&lastPing)
		require.NoError(t, err)
		require.NotNil(t, lastPing)
	})

	t.Run("ingestion does not serve the web UI", func(t *testing.T) {
		status, _, err := roleRequest(ctx, client, http.MethodGet, ingestion.ingestionAddr, "/")
		require.NoError(t, err)
		require.Equal(t, http.StatusNotFound, status)
	})

	t.Run("application rejects pings", func(t *testing.T) {
		status, _, err := roleRequest(ctx, client, http.MethodPost, server.applicationAddr, pingPath)
		require.NoError(t, err)
		require.Equal(t, http.StatusNotFound, status)
	})

	for _, worker := range []*roleProcess{scheduler, dispatcher, maintenance} {
		t.Run(worker.roles+" exposes only management", func(t *testing.T) {
			requireClosedListener(t, ctx, "application", worker.applicationAddr)
			requireClosedListener(t, ctx, "ingestion", worker.ingestionAddr)
		})
	}

	t.Run("scheduler failover and graceful shutdown", func(t *testing.T) {
		candidates := []*roleProcess{scheduler, combined}
		leader := waitForRoleLeader(t, ctx, client, candidates)
		stopRoleProcess(t, ctx, leader)

		stopped := func(p *roleProcess) bool { return p == leader }
		standby := slices.DeleteFunc(candidates, stopped)
		waitForRoleLeader(t, ctx, client, standby)

		survivors := slices.DeleteFunc(processes, stopped)

		// Signal every survivor before waiting so shutdowns can proceed together.
		for _, process := range survivors {
			require.NoError(t, process.command.Process.Signal(os.Interrupt), "%s", process.roles)
		}
		for _, process := range survivors {
			waitForRoleExit(t, ctx, process)
		}
	})
}

// TestRoleProcess runs Echo inside a child launched by TestDistributedRoles.
func TestRoleProcess(t *testing.T) {
	encoded := os.Getenv("ECHO_ROLE_TEST_ARGS")
	if encoded == "" {
		t.Skip("subprocess helper")
	}

	var args []string
	require.NoError(t, json.Unmarshal([]byte(encoded), &args))
	require.NoError(t, app.Run(context.Background(), args, web.Assets, "test", io.Discard, io.Discard))
}

// roleProcess tracks one Echo subprocess and publishes its exit result when done closes.
type roleProcess struct {
	// roles identifies the runtime components enabled in the subprocess.
	roles string
	// applicationAddr is the application listener address, even for worker-only roles.
	applicationAddr string
	// ingestionAddr is the dedicated report address.
	ingestionAddr string
	// managementAddr is the operational listener address.
	managementAddr string
	// command owns the subprocess.
	command *exec.Cmd
	// done closes after Wait returns and err has been assigned.
	done chan struct{}
	// err is the exit result, read only after done closes.
	err error
}

// roleDatabase creates an isolated schema shared by the parent test and all subprocesses.
func roleDatabase(t *testing.T, ctx context.Context, databaseURL string) (*pgx.Conn, string) {
	t.Helper()

	db, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.NoError(t, db.Close(cleanupCtx))
	})

	schema := "echo_roles_" + strings.ReplaceAll(uuid.NewV7().String(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = db.Exec(ctx, "CREATE SCHEMA "+quoted)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := db.Exec(cleanupCtx, "DROP SCHEMA "+quoted+" CASCADE")
		assert.NoError(t, err)
	})

	parsed, err := url.Parse(databaseURL)
	require.NoError(t, err)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()

	_, err = db.Exec(ctx, "SET search_path TO "+quoted)
	require.NoError(t, err)
	return db, parsed.String()
}

// reserveRoleAddresses holds all listeners until every process has distinct ports.
func reserveRoleAddresses(t *testing.T, processes []*roleProcess) {
	t.Helper()

	var listeners []net.Listener
	defer func() {
		for _, listener := range listeners {
			assert.NoError(t, listener.Close())
		}
	}()

	reserve := func() string {
		t.Helper()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		listeners = append(listeners, listener)
		return listener.Addr().String()
	}

	for _, process := range processes {
		process.applicationAddr = reserve()
		process.ingestionAddr = reserve()
		process.managementAddr = reserve()
	}
}

// start launches Echo with this process's listeners and registers bounded cleanup.
func (process *roleProcess) start(t *testing.T, ctx context.Context, databaseURL string) {
	t.Helper()

	args := []string{
		"--database-url", databaseURL,
		"--receiver-encryption-key", "0123456789abcdef0123456789abcdef",
		"--setup-token", "first-setup-token-at-least-32-characters",
		"--roles", process.roles,
		"--listen-address", process.applicationAddr,
		"--ingestion-listen-address", process.ingestionAddr,
		"--management-listen-address", process.managementAddr,
		"--metrics",
	}
	encoded, err := json.Marshal(args)
	require.NoError(t, err)

	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRoleProcess$")
	command.Env = append(os.Environ(), "ECHO_ROLE_TEST_ARGS="+string(encoded))
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	command.WaitDelay = 2 * time.Second
	require.NoError(t, command.Start())

	process.command = command
	process.done = make(chan struct{})
	go func() {
		process.err = command.Wait()
		close(process.done)
	}()
	t.Cleanup(func() {
		select {
		case <-process.done:
			return
		default:
		}
		_ = command.Process.Kill()
		select {
		case <-process.done:
		case <-time.After(5 * time.Second):
			t.Errorf("role %s did not exit during cleanup", process.roles)
		}
	})
}

// roleRequest probes a listener using the shared deadline and a short per-request timeout.
func roleRequest(ctx context.Context, client *http.Client, method, address, path string) (int, string, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://"+address+path, nil)
	if err != nil {
		return 0, "", err
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "text/plain")
	}

	response, err := client.Do(request)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close() //nolint:errcheck

	body, err := io.ReadAll(response.Body)
	return response.StatusCode, string(body), err
}

// waitForRoleCondition polls while ensuring the expected subprocesses remain alive.
func waitForRoleCondition(t *testing.T, ctx context.Context, processes []*roleProcess, condition func() bool, failure string) {
	t.Helper()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		require.NoError(t, ctx.Err(), "%s", failure)
		for _, process := range processes {
			select {
			case <-process.done:
				t.Fatalf("role %s stopped unexpectedly: %v", process.roles, process.err)
			default:
			}
		}
		if condition() {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s: %v", failure, ctx.Err())
		case <-ticker.C:
		}
	}
}

// waitForRoleReadiness waits for every management listener to report readiness.
func waitForRoleReadiness(t *testing.T, ctx context.Context, client *http.Client, processes []*roleProcess) {
	t.Helper()

	for _, process := range processes {
		waitForRoleCondition(t, ctx, processes, func() bool {
			status, _, err := roleRequest(ctx, client, http.MethodGet, process.managementAddr, "/readyz")
			return err == nil && status == http.StatusNoContent
		}, "role did not become ready: "+process.roles)
	}
}

// seedRoleSignal creates one ordinary interval signal after migrations have completed.
func seedRoleSignal(t *testing.T, ctx context.Context, db *pgx.Conn) string {
	t.Helper()

	var groupID, signalID string
	require.NoError(t, db.QueryRow(ctx, `
INSERT INTO groups (name, slug)
VALUES ('Roles', 'roles')
RETURNING id
`).Scan(&groupID))
	require.NoError(t, db.QueryRow(ctx, `
INSERT INTO signals (group_id, title, slug, expected_every_ns, grace_period_ns)
VALUES ($1, 'Job', 'job', 3600000000000, 60000000000)
RETURNING id
`, groupID).Scan(&signalID))
	return signalID
}

// requireClosedListener distinguishes a refused connection from timeouts and cancellation.
func requireClosedListener(t *testing.T, ctx context.Context, name, address string) {
	t.Helper()

	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("unexpected %s listener at %s", name, address)
	}
	require.ErrorIs(t, err, syscall.ECONNREFUSED, "%s listener at %s", name, address)
}

// waitForRoleLeader waits for a scheduler candidate to acquire leadership.
func waitForRoleLeader(t *testing.T, ctx context.Context, client *http.Client, candidates []*roleProcess) *roleProcess {
	t.Helper()

	var leader *roleProcess
	waitForRoleCondition(t, ctx, candidates, func() bool {
		for _, process := range candidates {
			status, body, err := roleRequest(ctx, client, http.MethodGet, process.managementAddr, "/metrics")
			if err == nil && status == http.StatusOK && strings.Contains(body, "\necho_worker_leader 1\n") {
				leader = process
				return true
			}
		}
		return false
	}, "scheduler did not elect a leader")
	return leader
}

// stopRoleProcess requests graceful shutdown and waits for a successful exit.
func stopRoleProcess(t *testing.T, ctx context.Context, process *roleProcess) {
	t.Helper()

	require.NoError(t, process.command.Process.Signal(os.Interrupt), "%s", process.roles)
	waitForRoleExit(t, ctx, process)
}

// waitForRoleExit waits for the subprocess to be reaped before the test deadline.
func waitForRoleExit(t *testing.T, ctx context.Context, process *roleProcess) {
	t.Helper()

	select {
	case <-process.done:
		require.NoError(t, process.err, "%s", process.roles)
	case <-ctx.Done():
		t.Fatalf("role %s did not shut down: %v", process.roles, ctx.Err())
	}
}
