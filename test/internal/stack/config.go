package stack

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
)

// New prepares generated configuration without starting containers.
func New(image, directory, mode string, registration bool) (State, error) {
	var s State
	if !ValidImage(image) || !validMode(mode) {
		return s, errors.New("invalid image or authentication mode")
	}

	suffix, err := randomHex(6)
	if err != nil {
		return s, err
	}

	port, err := freePort(directory)
	if err != nil {
		return s, err
	}

	ingestion, err := freePort(directory, port)
	if err != nil {
		return s, err
	}

	status, err := freePort(directory, port, ingestion)
	if err != nil {
		return s, err
	}

	token, err := randomHex(32)
	if err != nil {
		return s, err
	}

	key := make([]byte, 24)

	if _, err := rand.Read(key); err != nil {
		return s, err
	}

	s = State{
		Project:         "echo-playwright-" + suffix,
		Image:           image,
		Mode:            mode,
		Origin:          origin(port),
		DirectOrigin:    origin(port),
		IngestionOrigin: origin(ingestion),
		SetupToken:      token,
		Env: map[string]string{
			"ECHO_PLAYWRIGHT_IMAGE":     image,
			"SCREENSHOT_PORT":           strconv.Itoa(port),
			"STATUS_PORT":               strconv.Itoa(status),
			"INGESTION_PORT":            strconv.Itoa(ingestion),
			"SCREENSHOT_SETUP_TOKEN":    token,
			"SCREENSHOT_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(key),
			"E2E_AUTH_REGISTRATION":     strconv.FormatBool(registration),
		},
	}

	if err := s.prepareAuth(directory, port, ingestion, status); err != nil {
		return State{}, err
	}

	return s, nil
}

// origin constructs the public loopback URL for an allocated listener.
func origin(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}
