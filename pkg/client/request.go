package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// post sends a bounded plain-text request without exposing credentials or response bodies.
func (c *Client) post(ctx context.Context, endpoint, message string) error {
	ctx, cancel := context.WithTimeout(ctx, c.options.requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(message))
	if err != nil {
		return errors.New("construct Echo report")
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("User-Agent", c.options.userAgent)

	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("echo report request failed (network error or timeout)")
	}
	defer resp.Body.Close() // nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("echo rejected report (HTTP %d)", resp.StatusCode)
	}
	// A successful response acknowledges the report. Drain only a small body so
	// the transport can reuse its connection without trusting arbitrary response sizes.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}
