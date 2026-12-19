package stack

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// prepareAuth creates the proxy or OIDC settings and temporary realm file.
func (s *State) prepareAuth(directory string, port, ingestion, status int) error {
	if s.Mode == "local" {
		return nil
	}

	authPort, err := freePort(directory, port, ingestion, status, 8080, 8081, 8082, 8083)
	if err != nil {
		return err
	}

	if s.Mode == "proxy" {
		s.Origin = origin(authPort)
		s.Env["E2E_PROXY_PORT"] = strconv.Itoa(authPort)
		s.Env["ECHO_PLAYWRIGHT_PROXY_IMAGE"] = ProxyImage(s.Image)
		return nil
	}
	return s.prepareOIDC(authPort)
}

// prepareOIDC generates the issuer, secrets and realm configuration.
func (s *State) prepareOIDC(authPort int) error {
	s.Issuer = origin(authPort) + "/realms/echo-e2e"
	s.Env["E2E_KEYCLOAK_PORT"] = strconv.Itoa(authPort)
	s.Env["E2E_OIDC_ISSUER"] = s.Issuer
	for _, key := range []string{"E2E_OIDC_SESSION_SECRET", "E2E_OIDC_CLIENT_SECRET"} {
		value, err := randomHex(32)
		if err != nil {
			return err
		}

		s.Env[key] = value
	}
	return s.writeRealm()
}

// writeRealm creates the isolated Keycloak import with its generated callback and client secret.
func (s *State) writeRealm() error {
	template, err := os.ReadFile("test/e2e/compose/echo-e2e.json")
	if err != nil {
		return err
	}

	s.RealmDir, err = os.MkdirTemp("", "echo-oidc-")
	if err != nil {
		return err
	}

	path := filepath.Join(s.RealmDir, "echo-e2e.json")
	realm := strings.NewReplacer("__ECHO_CALLBACK__", s.Origin+"/auth/callback", "__ECHO_CLIENT_SECRET__", s.Env["E2E_OIDC_CLIENT_SECRET"]).Replace(string(template))

	if err := os.WriteFile(path, []byte(realm), 0600); err != nil {
		_ = os.RemoveAll(s.RealmDir)
		return err
	}
	// Keycloak's container user must be able to read the mounted realm.
	if err := os.Chmod(path, 0644); err != nil {
		_ = os.RemoveAll(s.RealmDir)
		return err
	}

	if err := os.Chmod(s.RealmDir, 0755); err != nil {
		_ = os.RemoveAll(s.RealmDir)
		return err
	}

	s.Env["E2E_REALM_FILE"] = path
	return nil
}
