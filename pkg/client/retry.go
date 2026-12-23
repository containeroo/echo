package client

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/containeroo/echo/pkg/ascii"
)

const (
	// DefaultMaxRetries is the number of additional attempts allowed for retryable reports.
	DefaultMaxRetries = 3
	// DefaultRetryInitialDelay is the first exponential backoff ceiling before jitter.
	DefaultRetryInitialDelay = time.Second
	// DefaultRetryMaxDelay caps locally calculated exponential backoff, not Retry-After.
	DefaultRetryMaxDelay = 10 * time.Second
	// DefaultReportTimeout bounds all attempts and delays for a single report.
	DefaultReportTimeout = 15 * time.Second
)

// WithMaxRetries sets the number of additional attempts; zero disables retries.
func WithMaxRetries(count int) Option {
	return func(options *clientOptions) { options.maxRetries = count }
}

// WithRetryInitialDelay sets the first exponential backoff ceiling before jitter.
func WithRetryInitialDelay(delay time.Duration) Option {
	return func(options *clientOptions) { options.retryInitialDelay = delay }
}

// WithRetryMaxDelay caps exponential backoff without shortening a server-requested delay.
func WithRetryMaxDelay(delay time.Duration) Option {
	return func(options *clientOptions) { options.retryMaxDelay = delay }
}

// WithReportTimeout bounds the entire reporting operation, including retries and waits.
func WithReportTimeout(timeout time.Duration) Option {
	return func(options *clientOptions) { options.reportTimeout = timeout }
}

// validateRetry rejects invalid retry budgets before sending any report.
func (o clientOptions) validateRetry() error {
	if o.maxRetries < 0 {
		return errors.New("max retries must not be negative")
	}

	if o.retryInitialDelay <= 0 || o.retryMaxDelay < o.retryInitialDelay {
		return errors.New("retry delays must be positive and maximum must not be below initial delay")
	}

	if o.reportTimeout <= 0 {
		return errors.New("report timeout must be positive")
	}

	return nil
}

// send attempts a report within one shared deadline, replaying ambiguous failures only when safe.
func (c *Client) send(ctx context.Context, endpoint, message, mediaType string, replaySafe bool) error {
	ctx, cancel := context.WithTimeout(ctx, c.options.reportTimeout)
	defer cancel()

	backoff := c.options.retryInitialDelay
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		err := c.post(ctx, endpoint, message, mediaType)
		if err == nil {
			return nil
		}

		if ctx.Err() != nil {
			return reportContextError(ctx, err)
		}

		if attempt >= c.options.maxRetries || !canRetry(err, replaySafe) {
			return err
		}

		if !waitRetry(ctx, retryDelay(backoff, err)) {
			return reportContextError(ctx, err)
		}

		backoff = nextBackoff(backoff, c.options.retryMaxDelay)
	}
}

// reportContextError preserves the last failure and any distinct context cancellation.
func reportContextError(ctx context.Context, err error) error {
	if cause := ctx.Err(); cause != nil && !errors.Is(err, cause) {
		return errors.Join(err, cause)
	}
	return err
}

// retryDelay applies equal jitter and honors Retry-After as a minimum, with extra jitter for server delays.
func retryDelay(backoff time.Duration, err error) time.Duration {
	half := backoff / 2
	delay := half + time.Duration(rand.Int64N(int64(backoff-half)+1))

	var response *HTTPError
	if errors.As(err, &response) && response.HasRetryAfter {
		// Add jitter after the requested minimum so overloaded clients do not all retry together.
		if response.RetryAfter > time.Duration(math.MaxInt64)-delay {
			return time.Duration(math.MaxInt64)
		}
		return response.RetryAfter + delay
	}

	return delay
}

// nextBackoff doubles the delay up to its ceiling without overflowing time.Duration.
func nextBackoff(current, ceiling time.Duration) time.Duration {
	if current > ceiling/2 {
		return ceiling
	}
	return current * 2
}

// waitRetry waits only if the delay fits inside the remaining report budget.
func waitRetry(ctx context.Context, delay time.Duration) bool {
	if deadline, ok := ctx.Deadline(); ok && delay >= time.Until(deadline) {
		return false
	}

	timer := time.NewTimer(delay)

	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// parseRetryAfter accepts HTTP delay-seconds or an HTTP date, saturating oversized delays.
func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if decimalDelay(value) {
		seconds, err := strconv.ParseUint(value, 10, 64)
		if err != nil || seconds > uint64(math.MaxInt64/int64(time.Second)) {
			return time.Duration(math.MaxInt64), true
		}
		return time.Duration(seconds) * time.Second, true
	}

	date, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}

	return max(0, date.Sub(now)), true
}

// decimalDelay identifies the unsigned decimal syntax of an HTTP delay-seconds value.
func decimalDelay(value string) bool {
	return value != "" && ascii.All(value, ascii.IsDigit[byte], "")
}
