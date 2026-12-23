package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// maxDiscardBodyBytes defines the max discard body bytes.
	maxDiscardBodyBytes = 4096
)

// post sends a bounded report without exposing credentials or response bodies.
func (c *Client) post(ctx context.Context, endpoint, message, mediaType string) error {
	ctx, cancel := context.WithTimeout(ctx, c.options.requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(message))
	if err != nil {
		return errors.New("construct echo report")
	}

	req.Header.Set("Content-Type", mediaType)
	req.Header.Set("User-Agent", c.options.userAgent)

	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return &requestError{temporary: temporaryTransportError(err)}
	}
	defer resp.Body.Close() // nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		delay, valid := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		return &HTTPError{
			StatusCode:    resp.StatusCode,
			RetryAfter:    delay,
			HasRetryAfter: valid,
		}
	}

	// A successful response acknowledges the report. Drain only a small body so
	// the transport can reuse its connection without trusting arbitrary response sizes.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscardBodyBytes))
	return nil
}
