package load

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func TestRemoteSession(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintln(w, "OK") }))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLoadWorkerProcess$")
	cmd.Env = append(os.Environ(), "ECHO_TEST_LOAD_WORKER=1")
	cmd.Stderr = os.Stderr

	session, err := startRemote(cmd, [][]string{{server.URL}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close() // nolint:errcheck

	warm, err := session.Measure(ctx, 150*time.Millisecond, 1, false)
	if err != nil || warm.Successful == 0 || warm.Failed() != 0 || warm.Client == nil || warm.Client.NewConnections == 0 {
		t.Fatalf("warmup: %+v %v", warm.Client, err)
	}

	result, err := session.Measure(ctx, 150*time.Millisecond, 2, true)
	if err != nil || result.Successful == 0 || result.Failed() != 0 || result.Client == nil {
		t.Fatalf("measurement: %+v %v", result.Client, err)
	}

	if result.Client.Platform != runtime.GOOS+"/"+runtime.GOARCH || result.Client.ReusedConnections == 0 {
		t.Fatalf("client observations: %+v", result.Client)
	}
	if result.Replicas[0] != result.Successful || result.PercentileMillis(95) <= 0 || len(result.SuccessfulPerSecond) == 0 {
		t.Fatal("result lost replica, histogram or timeline accounting")
	}
	var total int64
	for _, count := range result.histogram {
		total += count
	}
	if total != result.Successful {
		t.Fatal("histogram did not survive the remote protocol")
	}

	burst, err := session.Burst(ctx, time.Millisecond)
	if err != nil || burst.Burst == nil || burst.Successful != 1 || burst.PercentileMillis(99) <= 0 {
		t.Fatalf("remote burst: %v, %v", burst.Burst, err)
	}
}

func TestLoadWorkerProcess(t *testing.T) {
	if os.Getenv("ECHO_TEST_LOAD_WORKER") != "1" {
		return
	}

	if err := ServeSession(context.Background(), os.Stdin, os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	os.Exit(0)
}

func TestRemoteFailureAccounting(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLoadWorkerProcess$")
	cmd.Env = append(os.Environ(), "ECHO_TEST_LOAD_WORKER=1")

	session, err := startRemote(cmd, [][]string{{server.URL}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close() // nolint:errcheck

	result, err := session.Measure(ctx, 100*time.Millisecond, 1, false)
	if err != nil || result.Successful != 0 || result.Failed() == 0 || result.failures["HTTP 503"] != result.Failed() {
		t.Fatalf("lost remote failures: %v, %v", result.failures, err)
	}
}

func TestRemotePhaseCancellation(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLoadWorkerProcess$")
	cmd.Env = append(os.Environ(), "ECHO_TEST_LOAD_WORKER=1")
	session, err := startRemote(cmd, [][]string{{server.URL}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close() // nolint:errcheck
	phaseCtx, cancelPhase := context.WithCancel(ctx)
	defer cancelPhase()
	done := make(chan error, 1)
	go func() { _, err := session.Measure(phaseCtx, time.Minute, 1, false); done <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancelPhase()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	first := session.Close()
	second := session.Close()
	if first != second {
		t.Fatal("close did not preserve its result")
	}
}
