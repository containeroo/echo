package stack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/test/internal/docker"
)

// Compose executes a command scoped to this stack's generated project and configuration.
func (s State) Compose(ctx context.Context, output io.Writer, args ...string) error {
	files := []string{"compose", "-f", "test/e2e/compose/compose.yaml"}
	if s.Mode != "local" {
		files = append(files, "-f", "test/e2e/compose/compose."+s.Mode+".yaml")
	}
	files = append(files, "-p", s.Project)
	env := make([]string, 0, len(os.Environ())+len(s.Env))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := s.Env[key]; !replaced {
			env = append(env, entry)
		}
	}
	for key, value := range s.Env {
		env = append(env, key+"="+value)
	}
	return docker.Run(ctx, env, nil, output, os.Stderr, append(files, args...)...)
}

// Start starts the isolated stack and waits for its actual setup page and optional identity provider.
func (s *State) Start(ctx context.Context) error {
	if err := s.Compose(ctx, os.Stderr, "up", "--no-build", "-d"); err != nil {
		return err
	}
	if err := waitHTTP(ctx, s.Origin+"/setup", 90*time.Second, func(body []byte) bool { return bytes.Contains(body, []byte(`name="setupToken"`)) }); err != nil {
		return fmt.Errorf("Echo setup readiness: %w", err)
	}
	if s.Issuer != "" {
		if err := s.waitOIDC(ctx); err != nil {
			return err
		}
	}
	var output bytes.Buffer
	if err := s.Compose(ctx, &output, "port", "postgres", "5432"); err != nil {
		return err
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(output.String()))
	if err != nil || host != "127.0.0.1" {
		return errors.New("expected loopback PostgreSQL binding")
	}
	s.DatabasePort, err = strconv.Atoi(port)
	if err != nil || s.DatabasePort < 1 || s.DatabasePort > 65535 {
		return errors.New("invalid PostgreSQL port")
	}
	return nil
}

// waitOIDC verifies the exact configured issuer after Keycloak imports the realm.
func (s State) waitOIDC(ctx context.Context) error {
	return waitHTTP(ctx, s.Issuer+"/.well-known/openid-configuration", 180*time.Second, func(body []byte) bool {
		var response struct {
			Issuer string `json:"issuer"`
		}
		return json.Unmarshal(body, &response) == nil && response.Issuer == s.Issuer
	})
}

// waitHTTP retries bounded readiness requests with caller cancellation.
func waitHTTP(ctx context.Context, url string, timeout time.Duration, accept func([]byte) bool) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	return docker.Wait(ctx, 500*time.Millisecond, func(ctx context.Context) bool {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return false
		}
		response, err := client.Do(request)
		if err != nil {
			return false
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
		return err == nil && response.StatusCode == http.StatusOK && accept(body)
	})
}

// Stop removes only the resources owned by this project and keeps state on failure for retry.
func (s State) Stop(ctx context.Context, path string) error {
	if err := s.Compose(ctx, os.Stderr, "down", "--volumes", "--remove-orphans"); err != nil {
		return err
	}
	if s.RealmDir != "" {
		if err := os.RemoveAll(s.RealmDir); err != nil {
			return err
		}
	}
	return os.Remove(path)
}

// Persist updates the already-created private file with the resolved database port.
func (s State) Persist(path string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// SQL executes a browser test's explicit SQL against this disposable database.
func (s State) SQL(ctx context.Context, sql string) error {
	return s.Compose(ctx, os.Stderr, "exec", "-T", "postgres", "psql", "-X", "-v", "ON_ERROR_STOP=1", "-U", "echo", "-d", "echo", "-c", sql)
}
