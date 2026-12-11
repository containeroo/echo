package postgres

import (
	"testing"

	"github.com/containeroo/echo/internal/icon"
	"github.com/stretchr/testify/require"
)

// testIconCatalog loads the embedded icons for receiver validation.
func testIconCatalog(t *testing.T) *icon.Catalog {
	t.Helper()
	catalog, err := icon.Load("")
	require.NoError(t, err)
	return catalog
}
