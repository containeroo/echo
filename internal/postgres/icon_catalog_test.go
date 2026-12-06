package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/icon"
	"github.com/stretchr/testify/require"
)

func testIconCatalog(t *testing.T) *icon.Catalog {
	t.Helper()
	catalog, err := icon.Load("")
	require.NoError(t, err)
	return catalog
}
