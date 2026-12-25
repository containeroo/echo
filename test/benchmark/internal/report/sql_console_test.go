package report

import (
	"github.com/stretchr/testify/assert"
	"strings"
	"testing"
)

// TestStatementLabel verifies readable labels and query ID fallback.
func TestStatementLabel(t *testing.T) {
	t.Parallel()
	t.Run("batch lock", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "Batch lock", statementLabel(StatementCost{Query: "SELECT id FROM signals WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE SKIP LOCKED"}))
	})
	t.Run("unknown", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "Query 42", statementLabel(StatementCost{Query: "SELECT\n 1", QueryID: "42"}))
	})
	t.Run("snippet", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "SELECT 123", sqlSnippet("-- comment\nSELECT   123", 100))
		assert.Equal(t, "SELE…", sqlSnippet("SELECT 123", 5))
	})
	t.Run("formatted report", func(t *testing.T) {
		t.Parallel()
		var out strings.Builder
		r := Report{Extended: &ExtendedDiagnostics{Statements: []StatementCost{{Query: "SELECT\n 1", QueryID: "42", Calls: 2, ExecutionMillis: 4}}}}
		r.PrintSQL(NewWriter(&out))
		assert.Contains(t, out.String(), "Query 42")
		assert.Contains(t, out.String(), "SELECT 1")
	})
}
