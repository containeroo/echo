package postgres

import (
	"context"
	"crypto/cipher"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/icon"
	"github.com/containeroo/echo/internal/ingestion"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
)

// Store persists Echo application data.
type Store struct {
	// logger reports database startup work.
	logger *slog.Logger
	// quotas limits resource admission within the organization write lock.
	quotas group.Quotas
	// reportLimits applies shared admission to authenticated reports.
	reportLimits ingestion.ReportLimits
	// pingQueue optionally batches ordinary successes; configured before serving HTTP.
	pingQueue *ingestion.Queue
	// synchronousReports bounds direct reports waiting for or using the pool.
	synchronousReports chan struct{}
	// db owns the connection pool.
	db *pgxpool.Pool
	// icons validates installed icon selections.
	icons *icon.Catalog
	// cipher encrypts and authenticates receiver settings at rest.
	cipher cipher.AEAD
	// maintenancePolicy controls housekeeping schedules and retention.
	maintenancePolicy maintenance.Policy
	// maintenanceObserver records housekeeping work when metrics are enabled.
	maintenanceObserver maintenance.Observer
	// schedulerBatchSize bounds candidates locked in each deadline transaction.
	schedulerBatchSize int
	// retryPolicy controls queued notification retry budgets.
	retryPolicy signal.RetryPolicy
}

// New creates a PostgreSQL store using policies already validated by the caller.
func New(
	db *pgxpool.Pool,
	key string,
	catalog *icon.Catalog,
	housekeeping maintenance.Policy,
	retry signal.RetryPolicy,
) (*Store, error) {
	aead, err := receiverCipher(key)
	if err != nil {
		return nil, err
	}

	var synchronousReports chan struct{}
	if db != nil {
		// Allow a bounded number of reports to wait when all pool connections are busy.
		synchronousReports = make(chan struct{}, int(db.Config().MaxConns)*synchronousConcurrencyMultiplier)
	}

	return &Store{
		logger:             slog.Default(),
		db:                 db,
		synchronousReports: synchronousReports,
		icons:              catalog,
		cipher:             aead,
		maintenancePolicy:  housekeeping,
		retryPolicy:        retry,
		schedulerBatchSize: signal.DefaultSchedulerBatchSize,
	}, nil
}

// Open connects to PostgreSQL and applies migrations without starting role-specific work.
func Open(
	ctx context.Context,
	url, key string,
	maxConns, minIdleConns int32,
	logger *slog.Logger,
	catalog *icon.Catalog,
	housekeeping maintenance.Policy,
	retry signal.RetryPolicy,
) (*Store, error) {
	if logger == nil {
		return nil, errors.New("database logger is required")
	}

	config, err := databasePoolConfig(url, maxConns, minIdleConns)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	store, err := New(pool, key, catalog, housekeeping, retry)
	if err != nil {
		pool.Close()
		return nil, err
	}

	store.logger = logger
	if err := store.initialize(ctx, logger); err != nil {
		store.Close()
		return nil, err
	}

	return store, nil
}

// databasePoolConfig applies explicit pool limits to the parsed connection configuration.
func databasePoolConfig(url string, maxConns, minIdleConns int32) (*pgxpool.Config, error) {
	if maxConns < 0 || minIdleConns < 0 {
		return nil, errors.New("database connection limits cannot be negative")
	}

	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}

	if maxConns > 0 {
		config.MaxConns = maxConns
	}

	if minIdleConns > 0 {
		config.MinIdleConns = minIdleConns
	}

	if config.MinIdleConns > config.MaxConns {
		return nil, errors.New("database minimum idle connections exceed maximum connections")
	}

	return config, nil
}

// initialize checks connectivity and applies migrations.
func (s *Store) initialize(ctx context.Context, logger *slog.Logger) error {
	if err := s.PingDatabase(ctx); err != nil {
		return fmt.Errorf("connect database: %w", err)
	}

	if err := s.Migrate(ctx, logger); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	return nil
}

// PingDatabase checks database connectivity.
func (s *Store) PingDatabase(ctx context.Context) error { return s.db.Ping(ctx) }

// Close releases database connections.
func (s *Store) Close() {
	s.pingQueue.Close()
	s.db.Close()
}

// PoolStats returns a point-in-time snapshot of the application connection pool without acquiring a connection.
func (s *Store) PoolStats() *pgxpool.Stat { return s.db.Stat() }
