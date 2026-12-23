// Package client implements Echo's signal reporting protocol.
package client

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/containeroo/echo/pkg/ascii"
	"github.com/containeroo/echo/pkg/protocol"
)

// Option configures the reporting client's transport policy.
type Option func(*clientOptions)

const (
	// DefaultUserAgent identifies clients without explicit build metadata.
	DefaultUserAgent = "echo-go/dev"
	// DefaultRequestTimeout bounds each reporting request independently.
	DefaultRequestTimeout = 5 * time.Second
)

// clientOptions holds the immutable transport settings shared by all reports.
type clientOptions struct {
	// allowInsecureHTTP permits plain HTTP for non-loopback hosts.
	allowInsecureHTTP bool
	// requestTimeout bounds each reporting attempt.
	requestTimeout time.Duration
	// maxRetries limits additional attempts per report.
	maxRetries int
	// retryInitialDelay is the initial exponential backoff ceiling.
	retryInitialDelay time.Duration
	// retryMaxDelay caps the locally calculated backoff.
	retryMaxDelay time.Duration
	// reportTimeout bounds all attempts and delays.
	reportTimeout time.Duration
	// userAgent identifies the running build in every report.
	userAgent string
}

// WithAllowInsecureHTTP permits plain HTTP to non-loopback hosts without changing TLS verification.
func WithAllowInsecureHTTP() Option {
	return func(options *clientOptions) {
		options.allowInsecureHTTP = true
	}
}

// WithRequestTimeout overrides the default five-second per-attempt deadline.
func WithRequestTimeout(timeout time.Duration) Option {
	return func(options *clientOptions) {
		options.requestTimeout = timeout
	}
}

// WithUserAgent sets the identity sent with every HTTP request.
func WithUserAgent(userAgent string) Option {
	return func(options *clientOptions) {
		options.userAgent = userAgent
	}
}

// resolveOptions applies caller overrides to the default transport settings.
func resolveOptions(opts []Option) clientOptions {
	options := clientOptions{
		requestTimeout:    DefaultRequestTimeout,
		maxRetries:        DefaultMaxRetries,
		retryInitialDelay: DefaultRetryInitialDelay,
		retryMaxDelay:     DefaultRetryMaxDelay,
		reportTimeout:     DefaultReportTimeout,
		userAgent:         DefaultUserAgent,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	return options
}

// validate rejects invalid transport settings and retry budgets.
func (o clientOptions) validate() error {
	if o.requestTimeout <= 0 {
		return errors.New("request timeout must be positive")
	}

	if strings.TrimSpace(o.userAgent) == "" {
		return errors.New("user agent must not be blank")
	}

	if !ascii.All(o.userAgent, ascii.IsPrint[byte], "") {
		return errors.New("user agent must contain printable ASCII characters")
	}

	return o.validateRetry()
}

// Client sends reports to one signal using an optional signal token.
type Client struct {
	// options contains the validated transport policy.
	options clientOptions
	// url holds the immutable base reporting endpoint including any route prefix.
	url *url.URL
	// token optionally authenticates reports to the signal.
	token string
	// http executes requests without following redirects.
	http *http.Client
}

// New validates the signal connection settings before constructing a reporting client.
func New(pingURL, token string, opts ...Option) (*Client, error) {
	options := resolveOptions(opts)
	if err := options.validate(); err != nil {
		return nil, err
	}

	if err := protocol.ValidatePingToken(token); err != nil {
		return nil, err
	}

	parsed, err := parsePingURL(pingURL, options.allowInsecureHTTP)
	if err != nil {
		return nil, err
	}

	return &Client{
		options: options,
		url:     parsed,
		token:   token,
		http: &http.Client{
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}
