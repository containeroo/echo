// Package stack owns disposable Echo Compose environments for browser tests and interactive demos.
package stack

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// State is private stack metadata. It must be stored in a mode-0600 file.
type State struct {
	// Project isolates containers and volumes.
	Project string `json:"project"`
	// Image identifies the uniquely built application image.
	Image string `json:"image"`
	// Mode selects the optional authentication infrastructure.
	Mode string `json:"mode"`
	// Origin is the browser-visible URL.
	Origin string `json:"origin"`
	// DirectOrigin bypasses the test proxy.
	DirectOrigin string `json:"directOrigin"`
	// IngestionOrigin is the report URL.
	IngestionOrigin string `json:"ingestionOrigin"`
	// SetupToken authorizes initial setup.
	SetupToken string `json:"setupToken"`
	// Issuer identifies the optional Keycloak realm.
	Issuer string `json:"issuer,omitempty"`
	// Env contains generated Compose interpolation values.
	Env map[string]string `json:"env"`
	// RealmDir contains a generated realm configuration when OIDC is enabled.
	RealmDir string `json:"realmDir,omitempty"`
	// DatabasePort is the loopback-only PostgreSQL port allocated by Docker.
	DatabasePort int `json:"databasePort"`
}

// randomHex generates a fresh, URL-safe hexadecimal identifier.
func randomHex(size int) (string, error) {
	data := make([]byte, size)

	if _, err := rand.Read(data); err != nil {
		return "", err
	}

	return hex.EncodeToString(data), nil
}

// ImageName generates a unique image tag for one suite or demo.
func ImageName() (string, error) {
	suffix, err := randomHex(8)
	return "echo-playwright:" + suffix, err
}

// validName limits cleanup to generated project and image names.
func validName(value, prefix string, size int) bool {
	suffix, ok := strings.CutPrefix(value, prefix)
	if !ok || len(suffix) != size*2 {
		return false
	}

	_, err := hex.DecodeString(suffix)
	return err == nil && suffix == strings.ToLower(suffix)
}

// ValidImage reports whether the image is owned by this test tool.
func ValidImage(image string) bool { return validName(image, "echo-playwright:", 8) }

// ProxyImage derives the companion test proxy image tag from the suite image.
func ProxyImage(image string) string {
	return "echo-playwright-proxy:" + strings.TrimPrefix(image, "echo-playwright:")
}

// Save writes private state before Docker resources are allocated.
func (s State) Save(path string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}

	_, writeErr := f.Write(data)
	closeErr := f.Close()

	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(path)
		return err
	}

	return nil
}

// Load validates retained state before any destructive Compose operation.
func Load(path string) (State, error) {
	var state State

	data, err := os.ReadFile(path)
	if err != nil {
		return state, err
	}

	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}

	if !validName(state.Project, "echo-playwright-", 6) || !ValidImage(state.Image) || !validMode(state.Mode) {
		return state, errors.New("invalid test stack state")
	}
	if state.Env["ECHO_PLAYWRIGHT_IMAGE"] != state.Image {
		return state, errors.New("inconsistent test image")
	}
	if state.RealmDir != "" && (filepath.Dir(state.RealmDir) != filepath.Clean(os.TempDir()) || !strings.HasPrefix(filepath.Base(state.RealmDir), "echo-oidc-")) {
		return state, errors.New("invalid realm directory")
	}
	return state, nil
}

// validMode restricts Compose file selection to known modes.
func validMode(mode string) bool { return mode == "local" || mode == "proxy" || mode == "oidc" }

// freePort reserves a loopback port among cooperating workers for the duration of a suite.
func freePort(directory string, excluded ...int) (int, error) {
	for range 100 {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}

		port := listener.Addr().(*net.TCPAddr).Port
		_ = listener.Close()
		skip := slices.Contains(excluded, port)
		if skip {
			continue
		}

		err = os.Mkdir(filepath.Join(directory, strconv.Itoa(port)), 0700)
		if os.IsExist(err) {
			continue
		}

		return port, err
	}
	return 0, errors.New("could not reserve a loopback port")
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
	defer os.Remove(file.Name()) // nolint:errcheck

	_, writeErr := file.Write(data)

	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}

	return os.Rename(file.Name(), path)
}
