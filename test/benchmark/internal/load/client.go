// Package load generates concurrent HTTP pings and measures their outcomes.
package load

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// requestTimeout bounds individual requests, including the final drain.
	requestTimeout = 10 * time.Second
	// idleConnTimeout controls how long idle connections remain reusable.
	idleConnTimeout = 90 * time.Second
	// maxAcknowledgementBytes bounds the response body read by a ping.
	maxAcknowledgementBytes = 4096
)

// NewClient constructs the persistent HTTP client shared by all workers.
func NewClient(concurrency int) *http.Client {
	transport := &http.Transport{
		MaxIdleConns:        concurrency,
		MaxIdleConnsPerHost: concurrency,
		MaxConnsPerHost:     concurrency,
		IdleConnTimeout:     idleConnTimeout,
	}
	return &http.Client{
		Transport:     transport,
		Timeout:       requestTimeout,
		CheckRedirect: rejectRedirect,
	}
}

// rejectRedirect prevents redirects from disguising a failed ping.
func rejectRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// ping requires the exact success response and consumes its body for connection reuse.
func ping(ctx context.Context, client *http.Client, url string) string {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return "request error"
	}

	response, err := client.Do(request)
	if err != nil {
		return "transport: " + transportError(err)
	}
	defer response.Body.Close() // nolint:errcheck

	body, err := io.ReadAll(io.LimitReader(response.Body, maxAcknowledgementBytes))
	if err != nil {
		return "response read: " + transportError(err)
	}

	if response.StatusCode != http.StatusOK {
		return fmt.Sprintf("HTTP %d", response.StatusCode)
	}

	if string(body) != "OK\n" {
		return "unexpected acknowledgement"
	}
	return ""
}
