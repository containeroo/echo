package integration_test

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
	"github.com/stretchr/testify/require"
)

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
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := pgx.Connect(ctx, databaseURL)
	require.NoError(t, err)
	defer func() { _ = db.Close(context.Background()) }()
	schema := "echo_roles_" + strings.ReplaceAll(uuid.NewV7().String(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	_, err = db.Exec(ctx, "CREATE SCHEMA "+quoted)
	require.NoError(t, err)
	defer db.Exec(context.Background(), "DROP SCHEMA "+quoted+" CASCADE") //nolint:errcheck
	parsed, err := url.Parse(databaseURL)
	require.NoError(t, err)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	address := func() string {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer func() { _ = listener.Close() }()
		return listener.Addr().String()
	}
	serverAddress, serverManagement := address(), address()
	ingestAddress, ingestManagement := address(), address()
	workerAddress, workerManagement := address(), address()
	firstAllManagement, secondAllManagement := address(), address()
	done := make(chan error, 5)
	var processes []*exec.Cmd
	start := func(roles, appAddress, managementAddress string) {
		args := []string{
			"--database-url", parsed.String(), "--receiver-encryption-key", "0123456789abcdef0123456789abcdef",
			"--setup-token", "first-setup-token-at-least-32-characters", "--roles", roles,
			"--listen-address", appAddress, "--management-listen-address", managementAddress, "--metrics",
		}
		encoded, err := json.Marshal(args)
		require.NoError(t, err)
		command := exec.Command(os.Args[0], "-test.run=^TestRoleProcess$")
		command.Env = append(os.Environ(), "ECHO_ROLE_TEST_ARGS="+string(encoded))
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		require.NoError(t, command.Start())
		processes = append(processes, command)
		go func() { done <- command.Wait() }()
	}
	defer func() {
		for _, process := range processes {
			_ = process.Process.Kill()
		}
	}()
	start("server", serverAddress, serverManagement)
	start("ingestion", ingestAddress, ingestManagement)
	start("scheduler,dispatcher,maintenance", workerAddress, workerManagement)
	start("server,ingestion,scheduler,dispatcher,maintenance", address(), firstAllManagement)
	start("server,ingestion,scheduler,dispatcher,maintenance", address(), secondAllManagement)
	for _, management := range []string{serverManagement, ingestManagement, workerManagement, firstAllManagement, secondAllManagement} {
		for {
			response, err := http.Get("http://" + management + "/readyz")
			if err == nil {
				_ = response.Body.Close()
				if response.StatusCode == http.StatusNoContent {
					break
				}
			}
			select {
			case err := <-done:
				t.Fatalf("role stopped before readiness: %v", err)
			case <-ctx.Done():
				t.Fatal("role did not become ready")
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	_, err = db.Exec(ctx, "SET search_path TO "+quoted)
	require.NoError(t, err)
	var groupID, signalID string
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO groups (name, slug) VALUES ('Roles', 'roles') RETURNING id`).Scan(&groupID))
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO signals (group_id, title, slug, expected_every_ns, grace_period_ns) VALUES ($1, 'Job', 'job', 3600000000000, 60000000000) RETURNING id`, groupID).Scan(&signalID))
	response, err := http.Post("http://"+ingestAddress+"/ping/"+signalID, "text/plain", nil)
	require.NoError(t, err)
	_ = response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	var lastPing *time.Time
	require.NoError(t, db.QueryRow(ctx, `SELECT last_ping FROM signal_state WHERE id = $1`, signalID).Scan(&lastPing))
	require.NotNil(t, lastPing)
	response, err = http.Get("http://" + ingestAddress + "/")
	require.NoError(t, err)
	_ = response.Body.Close()
	require.Equal(t, http.StatusNotFound, response.StatusCode)
	response, err = http.Post("http://"+serverAddress+"/ping/"+signalID, "text/plain", nil)
	require.NoError(t, err)
	_ = response.Body.Close()
	require.NotEqual(t, http.StatusOK, response.StatusCode)
	connection, err := net.DialTimeout("tcp", workerAddress, 100*time.Millisecond)
	if err == nil {
		_ = connection.Close()
	}
	require.Error(t, err, "worker-only role must not open the application listener")
	managements := []string{workerManagement, firstAllManagement, secondAllManagement}
	leader := -1
	for leader == -1 {
		for index, management := range managements {
			response, err := http.Get("http://" + management + "/metrics")
			if err != nil {
				continue
			}
			data, err := io.ReadAll(response.Body)
			_ = response.Body.Close()
			require.NoError(t, err)
			if strings.Contains(string(data), "\necho_worker_leader 1\n") {
				leader = index
				break
			}
		}
		if leader == -1 {
			select {
			case <-ctx.Done():
				t.Fatal("scheduler did not elect a leader")
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	require.NoError(t, processes[leader+2].Process.Signal(os.Interrupt))
	successor := false
	for !successor {
		for index, management := range managements {
			if index == leader {
				continue
			}
			response, err := http.Get("http://" + management + "/metrics")
			if err != nil {
				continue
			}
			data, err := io.ReadAll(response.Body)
			_ = response.Body.Close()
			require.NoError(t, err)
			if strings.Contains(string(data), "\necho_worker_leader 1\n") {
				successor = true
				break
			}
		}
		if !successor {
			select {
			case <-ctx.Done():
				t.Fatal("scheduler did not elect a successor")
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	for index, process := range processes {
		if index != leader+2 {
			require.NoError(t, process.Process.Signal(os.Interrupt))
		}
	}
	for range processes {
		require.NoError(t, <-done)
	}
}
