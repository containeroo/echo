package report

import (
	_ "embed"
	"fmt"
	"strings"
	"text/tabwriter"
	"text/template"

	"github.com/containeroo/echo/test/benchmark/internal/config"
)

// statementLabel describes known ingestion statements and identifies unknown SQL.
func statementLabel(cost StatementCost) string {
	query := strings.ToLower(strings.Join(strings.Fields(cost.Query), " "))

	switch {
	case strings.HasPrefix(query, "with policy as materialized") && strings.Contains(query, "update signal_state as s"):
		if strings.Contains(query, "from unnest(") {
			return "Batch write"
		}
		if strings.Contains(query, "from (values (") {
			return "Single write"
		}
	case strings.HasPrefix(query, "select id from signals where id = any(") && strings.Contains(query, "for update"):
		return "Batch lock"
	case strings.HasPrefix(query, "select id from signals where id =") && strings.Contains(query, "for update"):
		return "Single lock"
	case strings.HasPrefix(query, "select id, coalesce(ping_alias,"):
		return "Batch lookup"
	case strings.HasPrefix(query, "select id, alerting,"):
		return "Single lookup"
	case query == "commit":
		return "Commit"
	case query == "begin":
		return "Begin"
	}
	if cost.QueryID != "" {
		return "Query " + cost.QueryID
	}

	return fmt.Sprintf("%.88q", strings.Join(strings.Fields(cost.Query), " "))
}

// PrintSQL renders concise execution and WAL rankings without raw multiline SQL.
func (r Report) PrintSQL(output *Writer, widths ...int) {
	width := sqlWidth(widths)
	if r.Extended == nil {
		return
	}

	if len(r.Extended.Statements) > 0 {
		var rows []sqlExecutionRow
		for _, cost := range r.Extended.Statements {
			if cost.Calls > 0 {
				rows = append(rows, sqlExecutionRow{
					statementLabel(cost),
					sqlSnippet(cost.Query, width),
					cost.ExecutionMillis,
					cost.Calls,
					cost.ExecutionMillis / float64(cost.Calls),
				})
			}
		}

		table := tabwriter.NewWriter(output, 0, 4, 2, ' ', 0)
		if err := sqlExecutionTemplate.Execute(table, rows); err != nil {
			output.fail(err)
			return
		}

		if err := table.Flush(); err != nil {
			output.fail(err)
		}

	}

	r.PrintStatementWAL(output, width)
}

// sqlExecutionRow holds one formatted execution ranking entry.
type sqlExecutionRow struct {
	Label string
	Query string
	Total float64
	Calls int64
	Mean  float64
}

//go:embed sql_execution.txt.tmpl
var sqlExecutionSource string

// sqlExecutionTemplate defines the execution ranking layout.
var sqlExecutionTemplate = template.Must(template.New("sql execution").Parse(sqlExecutionSource))

// sqlWidth resolves the optional console width.
func sqlWidth(widths []int) int {
	if len(widths) == 0 || widths[0] <= 0 {
		return config.DefaultSQLWidth
	}
	return min(widths[0], config.MaxSQLWidth)
}

// sqlSnippet flattens SQL and removes standalone line comments for display only.
func sqlSnippet(query string, width int) string {
	var lines []string
	for line := range strings.SplitSeq(query, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		lines = append(lines, line)
	}

	text := []rune(strings.Join(strings.Fields(strings.Join(lines, " ")), " "))
	if len(text) <= width {
		return string(text)
	}

	return string(text[:width-1]) + "…"
}
