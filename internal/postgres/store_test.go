package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/containeroo/echo/internal/group"
	"github.com/containeroo/echo/internal/maintenance"
	"github.com/containeroo/echo/internal/signal"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func testStore(t *testing.T) *Store {
	t.Helper()

	url := os.Getenv("ECHO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set ECHO_TEST_DATABASE_URL to test PostgreSQL")
	}

	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	require.NoError(t, err)

	t.Cleanup(pool.Close)
	schema := pgx.Identifier{fmt.Sprintf("echo_test_%d", time.Now().UnixNano())}.Sanitize()
	_, err = pool.Exec(ctx, `
CREATE SCHEMA
`+schema)
	require.NoError(t, err)

	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), `
DROP SCHEMA
`+schema+`
CASCADE
`)
		require.NoError(t, err)
	})

	cfg, err := pgxpool.ParseConfig(url)
	require.NoError(t, err)

	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = max(cfg.MaxConns, 4)
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)

	t.Cleanup(db.Close)
	s, err := New(
		db,
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		testIconCatalog(t),
		maintenance.DefaultPolicy(),
		signal.DefaultRetryPolicy(),
	)
	require.NoError(t, err)
	require.NoError(t, s.Migrate(ctx, slog.Default()))
	require.NoError(t, s.CreateInitialAdministrator(ctx, "admin", "hash"))
	return s
}

func createGroup(t *testing.T, s *Store, name string) string {
	t.Helper()

	id, err := s.CreateGroup(t.Context(), "admin", name)
	require.NoError(t, err)
	return id
}

func scoped(t *testing.T, actor, id string) context.Context {
	t.Helper()

	return group.WithScope(t.Context(), group.Scope{Actor: actor, GroupID: id})
}

func globalScope(t *testing.T, actor string) context.Context {
	t.Helper()

	return group.WithScope(t.Context(), group.Scope{Actor: actor, Global: true})
}

func createSignal(
	t *testing.T,
	s *Store,
	ctx context.Context,
	record signal.Record,
) signal.Record {
	t.Helper()

	id, err := s.SaveSignal(ctx, record)
	require.NoError(t, err)

	saved, err := s.Signal(ctx, id)
	require.NoError(t, err)
	return saved
}

func createReceiver(
	t *testing.T,
	s *Store,
	ctx context.Context,
	record signal.Receiver,
) signal.ReceiverMetadata {
	t.Helper()

	id, err := s.SaveReceiver(ctx, record)
	require.NoError(t, err)

	metadata, err := s.ReceiverMetadata(ctx, id)
	require.NoError(t, err)
	return metadata
}

func TestStorePolicies(t *testing.T) {
	t.Parallel()

	housekeeping := maintenance.Policy{
		HistoryRetention:      48 * time.Hour,
		NotificationRetention: 72 * time.Hour,
		Interval:              2 * time.Hour,
	}
	retry := signal.RetryPolicy{
		MaxAttempts:  7,
		InitialDelay: 15 * time.Second,
		MaxDelay:     30 * time.Second,
	}
	store, err := New(
		nil,
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		testIconCatalog(t),
		housekeeping,
		retry,
	)
	require.NoError(t, err)
	require.Equal(t, housekeeping, store.maintenancePolicy)
	require.Equal(t, retry, store.retryPolicy)
}
