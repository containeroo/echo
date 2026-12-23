// Package system collects bounded, on-demand operational snapshots.
package system

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/containeroo/echo/internal/signal"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	// maxMetricsHeaderBytes defines the max metrics header bytes.
	maxMetricsHeaderBytes = 32 << 10
	// databaseProbeTimeout defines the database probe timeout.
	databaseProbeTimeout = 3 * time.Second
)

const (
	// refreshInterval limits collection frequency per server.
	refreshInterval = 10 * time.Second
	// collectionTimeout bounds an entire refresh.
	collectionTimeout = 5 * time.Second
	// requestTimeout bounds an individual remote scrape.
	requestTimeout = 2 * time.Second
	// maxTargets limits discovery and response size.
	maxTargets = 64
	// concurrency limits simultaneous remote requests.
	concurrency = 4
	// maxBody bounds each exposition response.
	maxBody = 1 << 20
)

// Snapshot separates shared database state from instance observations.
type Snapshot struct {
	// At records the collection time.
	At time.Time
	// Instances contains individual scrape results.
	Instances []Instance
	// Database contains shared state when available.
	Database *signal.OperationalSnapshot
	// Warning reports incomplete discovery or collection.
	Warning string
}

// Service owns deployment-configured discovery and a short-lived snapshot cache.
type Service struct {
	// targets contains trusted management addresses.
	targets []string
	// local gathers process-local metrics without HTTP exposition.
	local prometheus.Gatherer
	// database reads shared state once per collection.
	database func(context.Context) (signal.OperationalSnapshot, error)
	// client performs direct, bounded HTTP requests.
	client *http.Client
	// mu protects collection admission and cached snapshots.
	mu sync.Mutex
	// collecting indicates an active refresh.
	collecting bool
	// latest holds the last completed snapshot.
	latest Snapshot
}

// New validates configured addresses without resolving them at startup.
func New(targets []string, local prometheus.Gatherer, database func(context.Context) (signal.OperationalSnapshot, error)) (*Service, error) {
	if len(targets) > maxTargets {
		return nil, errors.New("too many system targets")
	}

	for _, target := range targets {
		host, port, err := net.SplitHostPort(target)
		if err != nil || host == "" {
			return nil, errors.New("system targets must be host:port addresses")
		}

		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return nil, errors.New("invalid system target port")
		}
	}

	return &Service{
		targets:  append([]string(nil), targets...),
		local:    local,
		database: database,
		client: &http.Client{
			Timeout:       requestTimeout,
			Transport:     &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: maxMetricsHeaderBytes},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Latest returns the last completed snapshot without collecting anything.
func (s *Service) Latest() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latest
}

// Refresh admits at most one collection and reuses recent results.
func (s *Service) Refresh(ctx context.Context) Snapshot {
	s.mu.Lock()
	if ctx.Err() != nil || s.collecting || time.Since(s.latest.At) < refreshInterval {
		result := s.latest
		s.mu.Unlock()
		return result
	}

	s.collecting = true
	s.mu.Unlock()

	collectionCtx, cancel := context.WithTimeout(ctx, collectionTimeout)
	defer cancel()

	result := s.collect(collectionCtx)
	result.At = time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.collecting = false
	// A disconnected browser must not replace a valid shared snapshot or throttle the next refresh.
	if ctx.Err() == nil {
		s.latest = result
	}
	return s.latest
}

// collect reads instance metrics and shared database state independently.
func (s *Service) collect(ctx context.Context) Snapshot {
	var result Snapshot

	var wg sync.WaitGroup
	wg.Go(func() {
		if s.database == nil {
			return
		}
		dbctx, cancel := context.WithTimeout(ctx, databaseProbeTimeout)
		defer cancel()

		value, err := s.database(dbctx)
		if err == nil {
			result.Database = &value
		}
	})

	result.Instances, result.Warning = s.instances(ctx)
	wg.Wait()

	return result
}
