package signal

import "time"

const (
	// DefaultMaxAttempts includes the initial delivery attempt.
	DefaultMaxAttempts = 3
	// DefaultRetryInitialDelay is the first retry delay.
	DefaultRetryInitialDelay = 10 * time.Second
	// DefaultRetryMaxDelay caps exponential backoff.
	DefaultRetryMaxDelay = 5 * time.Minute
	// MaxDeliveryAttempts bounds each explicit attempt budget.
	MaxDeliveryAttempts = 100
	// MinRetryDelay prevents immediate repeated delivery attempts.
	MinRetryDelay = time.Second
	// MaxRetryDelay bounds persisted retry deadlines.
	MaxRetryDelay = 24 * time.Hour
)

// RetryPolicy configures bounded retry budgets and exponential backoff.
type RetryPolicy struct {
	// MaxAttempts includes the original processing attempt.
	MaxAttempts int
	// InitialDelay is the delay following the first failure.
	InitialDelay time.Duration
	// MaxDelay caps subsequent exponential delays.
	MaxDelay time.Duration
}

// DefaultRetryPolicy returns the default delivery settings.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts:  DefaultMaxAttempts,
		InitialDelay: DefaultRetryInitialDelay,
		MaxDelay:     DefaultRetryMaxDelay,
	}
}

// Delay returns the bounded exponential delay after a failed attempt in the current budget.
func (p RetryPolicy) Delay(attempt int) time.Duration {
	delay := p.InitialDelay
	for i := 1; i < attempt && delay < p.MaxDelay; i++ {
		if delay > p.MaxDelay/2 { // cap before doubling to avoid exceeding the limit or overflowing
			return p.MaxDelay
		}
		delay *= 2
	}
	return min(delay, p.MaxDelay)
}
