package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/containeroo/echo/internal/app"
	"github.com/containeroo/echo/web"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// roleProcess tracks one Echo subprocess and publishes its exit result when done closes.
type roleProcess struct {
	// roles identifies the runtime components enabled in the subprocess.
	roles string
	// address is the application listener address, even for worker-only roles.
	address string
	// ingestion is the dedicated report address.
	ingestion string
	// management is the operational listener address.
	management string
	// command owns the subprocess.
	command *exec.Cmd
	// done closes after Wait returns and err has been assigned.
	done chan struct{}
	// err is the exit result, read only after done closes.
	err error
}

func TestRoleProcess(t *testing.T) {
	encoded := os.Getenv("ECHO_ROLE_TEST_ARGS")
	if encoded == "" {
		t.Skip("subprocess helper")
	}

	var args []string
	require.NoError(t, json.Unmarshal([]byte(encoded), &args))
	require.NoError(t, app.Run(context.Background(), args, web.Assets, "test", io.Discard, io.Discard))
}

func TestDistributedRoles(t *testing.T) {
	databaseURL := os.Getenv("ECHO_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set ECHO_TEST_DATABASE_URL to test distributed roles")
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	db, isolatedURL := roleDatabase(t, ctx, databaseURL)
	addresses := roleAddresses(t, 18)
	server := startRoleProcess(t, ctx, isolatedURL, "server", addresses[0], addresses[1], addresses[2])
	ingestion := startRoleProcess(t, ctx, isolatedURL, "ingestion", addresses[3], addresses[4], addresses[5])
	scheduler := startRoleProcess(t, ctx, isolatedURL, "scheduler", addresses[6], addresses[7], addresses[8])
	dispatcher := startRoleProcess(t, ctx, isolatedURL, "dispatcher", addresses[9], addresses[10], addresses[11])
	maintenance := startRoleProcess(t, ctx, isolatedURL, "maintenance", addresses[12], addresses[13], addresses[14])
	combined := startRoleProcess(t, ctx, isolatedURL, "server,ingestion,scheduler,dispatcher,maintenance", addresses[15], addresses[16], addresses[17])
	processes := []*roleProcess{server, ingestion, scheduler, dispatcher, maintenance, combined}

	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	waitForRoleReadiness(t, ctx, client, processes)

	signalID := seedRoleSignal(t, ctx, db)
	verifyRoleRoutes(t, ctx, client, db, server, ingestion, signalID)
	verifyWorkerListeners(t, ctx, scheduler)
	verifyWorkerListeners(t, ctx, dispatcher)
	verifyWorkerListeners(t, ctx, maintenance)

	candidates := []*roleProcess{scheduler, combined}
	leader := waitForRoleLeader(t, ctx, client, candidates)
	stopRoleProcess(t, ctx, leader)

	// Exclude the stopped leader from subsequent polling and shutdown.
	var survivors, standbys []*roleProcess
	for _, process := range processes {
		if process != leader {
			survivors = append(survivors, process)
		}
	}
	for _, process := range candidates {
		if process != leader {
			standbys = append(standbys, process)
		}
	}
	waitForRoleLeader(t, ctx, client, standbys)

	// Signal every remaining process before waiting so shutdowns can proceed together.
	for _, process := range survivors {
		require.NoError(t, process.command.Process.Signal(os.Interrupt), "%s", process.roles)
	}
	for _, process := range survivors {
		waitForRoleExit(t, ctx, process)
	}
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

// roleAddresses reserves distinct loopback addresses until the entire set has been allocated.
func roleAddresses(t *testing.T, count int) []string {
	t.Helper()

	listeners := make([]net.Listener, 0, count)
	defer func() {
		for _, listener := range listeners {
			_ = listener.Close()
		}
	}()

	addresses := make([]string, 0, count)
	for range count {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		listeners = append(listeners, listener)
		addresses = append(addresses, listener.Addr().String())
	}
	return addresses
}

// startRoleProcess launches the real application in a subprocess and registers bounded cleanup.
func startRoleProcess(t *testing.T, ctx context.Context, databaseURL, roles, address, management, ingestion string) *roleProcess {
	t.Helper()

	args := []string{
		"--database-url", databaseURL,
		"--receiver-encryption-key", "0123456789abcdef0123456789abcdef",
		"--setup-token", "first-setup-token-at-least-32-characters",
		"--roles", roles,
		"--listen-address", address,
		"--ingestion-listen-address", ingestion,
		"--management-listen-address", management,
		"--metrics",
	}
	encoded, err := json.Marshal(args)
	require.NoError(t, err)

	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRoleProcess$")
	command.Env = append(os.Environ(), "ECHO_ROLE_TEST_ARGS="+string(encoded))
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	command.WaitDelay = 2 * time.Second
	require.NoError(t, command.Start())

	process := &roleProcess{
		roles:      roles,
		address:    address,
		ingestion:  ingestion,
		management: management,
		command:    command,
		done:       make(chan struct{}),
	}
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
			t.Errorf("role %s did not exit during cleanup", roles)
		}
	})
	return process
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
			status, _, err := roleRequest(ctx, client, http.MethodGet, process.management, "/readyz")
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

// verifyRoleRoutes checks durable ingestion and the application listener boundaries.
func verifyRoleRoutes(t *testing.T, ctx context.Context, client *http.Client, db *pgx.Conn, server, ingestion *roleProcess, signalID string) {
	t.Helper()

	status, _, err := roleRequest(ctx, client, http.MethodPost, ingestion.ingestion, "/ping/"+signalID)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)

	var lastPing *time.Time
	require.NoError(t, db.QueryRow(ctx, `
SELECT last_ping
FROM signal_state
WHERE id = $1
`, signalID).Scan(&lastPing))
	require.NotNil(t, lastPing)

	status, _, err = roleRequest(ctx, client, http.MethodGet, ingestion.ingestion, "/")
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, status)

	status, _, err = roleRequest(ctx, client, http.MethodPost, server.address, "/ping/"+signalID)
	require.NoError(t, err)
	require.NotEqual(t, http.StatusOK, status)
}

// verifyWorkerListeners ensures each dedicated worker exposes only management HTTP.
func verifyWorkerListeners(t *testing.T, ctx context.Context, worker *roleProcess) {
	t.Helper()

	dialer := &net.Dialer{Timeout: 100 * time.Millisecond}
	connection, err := dialer.DialContext(ctx, "tcp", worker.address)
	if err == nil {
		_ = connection.Close()
	}
	require.Error(t, err, "%s must not open the application listener", worker.roles)

	connection, err = dialer.DialContext(ctx, "tcp", worker.ingestion)
	if err == nil {
		_ = connection.Close()
	}
	require.Error(t, err, "%s must not open the ingestion listener", worker.roles)
}

// waitForRoleLeader waits for a scheduler candidate to acquire leadership.
func waitForRoleLeader(t *testing.T, ctx context.Context, client *http.Client, candidates []*roleProcess) *roleProcess {
	t.Helper()

	var leader *roleProcess
	waitForRoleCondition(t, ctx, candidates, func() bool {
		for _, process := range candidates {
			status, body, err := roleRequest(ctx, client, http.MethodGet, process.management, "/metrics")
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
