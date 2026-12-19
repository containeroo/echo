package client

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/containeroo/echo/pkg/protocol"
)

var (
	// errInvalidExecutionID indicates that invalid execution UUID.
	errInvalidExecutionID = errors.New("invalid execution UUID")
)

// Ping sends an ordinary uncorrelated heartbeat.
func (c *Client) Ping(ctx context.Context) error { return c.report(ctx, "", "", "") }

// Start opens a correlated execution.
func (c *Client) Start(ctx context.Context, id string) error {
	if !protocol.ValidRunID(id) {
		return errors.New("start requires a valid execution UUID")
	}

	return c.report(ctx, protocol.PathStart, id, "")
}

// Complete reports a numeric exit code and optional success summary or failure diagnostic.
func (c *Client) Complete(ctx context.Context, id string, code int, message string) error {
	if !protocol.ValidExitCode(code) {
		return fmt.Errorf("exit code must be between 0 and %d", protocol.MaxExitCode)
	}

	if code == 0 && message != "" && !protocol.ValidRunID(id) {
		return errors.New("success summary requires a valid execution UUID")
	}

	return c.report(ctx, strconv.Itoa(code), id, message)
}

// Heartbeat renews liveness for an existing correlated execution.
func (c *Client) Heartbeat(ctx context.Context, id string) error {
	if !protocol.ValidRunID(id) {
		return errors.New("heartbeat requires a valid execution UUID")
	}

	return c.report(ctx, protocol.PathHeartbeat, id, "")
}

// Progress reports actual progress and renews liveness for an existing execution.
func (c *Client) Progress(ctx context.Context, id, message string) error {
	if !protocol.ValidRunID(id) {
		return errors.New("progress requires a valid execution UUID")
	}

	return c.report(ctx, protocol.PathProgress, id, message)
}

// Fail reports an explicit failure without a numeric exit code.
func (c *Client) Fail(ctx context.Context, id, message string) error {
	return c.report(ctx, protocol.PathFail, id, message)
}

// report submits a bounded reporting operation and never includes credentials or response bodies in errors.
func (c *Client) report(ctx context.Context, action, id, message string) error {
	if id != "" && !protocol.ValidRunID(id) {
		return errInvalidExecutionID
	}

	if err := protocol.ValidateMessage(message); err != nil {
		return err
	}

	// Each request owns a copy so concurrent reports cannot alter the base URL.
	u := *c.url
	if action != "" {
		u.Path += "/" + action
	}

	if id != "" {
		q := u.Query()
		q.Set(protocol.RunIDQuery, id)
		u.RawQuery = q.Encode()
	}

	// Only correlated starts and terminal reports have server-side duplicate protection.
	replaySafe := id != "" &&
		action != protocol.PathHeartbeat &&
		action != protocol.PathProgress

	return c.send(ctx, u.String(), message, replaySafe)
}
