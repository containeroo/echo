// Package profile exports one runtime capture from a disposable benchmark instance.
package profile

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/containeroo/echo/test/benchmark/internal/config"
	"github.com/containeroo/echo/test/benchmark/internal/report"
	"github.com/containeroo/echo/test/internal/profile/protocol"
)

const (
	// profileTimeoutGrace defines the profile timeout grace.
	profileTimeoutGrace = 15 * time.Second
)

// Result transfers the capture metadata or error to the benchmark coordinator.
type Result struct {
	// Profile describes the saved artifact when capture succeeded.
	Profile *report.Profile
	// Err prevents publishing a successful profiled report after a capture failure.
	Err error
}

// Start collects the requested profile after measured load has begun, not during warmup.
func Start(ctx context.Context, settings config.Profiling, output string) <-chan Result {
	done := make(chan Result, 1)
	go func() {
		profile, err := capture(ctx, settings, output)
		done <- Result{Profile: profile, Err: err}
	}()
	return done
}

// capture exports a bounded binary response using a direct, non-redirecting local HTTP client.
func capture(ctx context.Context, settings config.Profiling, output string) (*report.Profile, error) {
	mode := protocol.Mode(settings.Mode)
	delay := protocol.StartDelay
	if mode == protocol.ModeHeap {
		delay += settings.Duration
	}

	if err := wait(ctx, delay); err != nil {
		return nil, err
	}

	address := settings.URL + "/profile"
	if mode != protocol.ModeHeap {
		address += "?seconds=" + strconv.FormatInt(int64(settings.Duration/time.Second), 10)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Authorization", "Bearer "+settings.Token)
	client := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   settings.Duration + profileTimeoutGrace,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	requestedAt := time.Now().UTC()

	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request %s profile: %w", mode, err)
	}
	defer response.Body.Close() // nolint:errcheck
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s profiling returned HTTP %d", mode, response.StatusCode)
	}

	file, size, err := save(ctx, output, mode, response.Body)
	if err != nil {
		return nil, err
	}

	return &report.Profile{
		Mode:        settings.Mode,
		Duration:    settings.Duration,
		Replica:     1,
		File:        file,
		Bytes:       size,
		RequestedAt: requestedAt,
		ReceivedAt:  time.Now().UTC(),
	}, nil
}

// wait allows cancellation before the profile request starts.
func wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return errors.Join(errors.New("profiling interrupted"), ctx.Err())
	}
}
