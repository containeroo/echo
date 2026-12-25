package report

import (
	"bytes"
	_ "embed"
	"text/tabwriter"
	"text/template"
)

//go:embed console.txt.tmpl
var consoleSource string

// consoleTemplate defines the shared section layout.
var consoleTemplate = template.Must(template.New("console").Parse(consoleSource))

// consoleRow holds one formatted measurement.
type consoleRow struct{ Label, Value string }

// consoleSection groups related measurements.
type consoleSection struct {
	Title string
	Rows  []consoleRow
}

// consoleSections builds the presentation independently of output.
type consoleSections []consoleSection

// section starts a new group.
func (s *consoleSections) section(title string) { *s = append(*s, consoleSection{Title: title}) }

// row appends a measurement to the current group.
func (s *consoleSections) row(label, value string) {
	if len(*s) == 0 {
		s.section("PostgreSQL")
	}

	last := &(*s)[len(*s)-1]

	last.Rows = append(last.Rows, consoleRow{label, value})
}

// renderConsole writes the template using aligned columns.
func renderConsole(output *Writer, sections []consoleSection) {
	var buffer bytes.Buffer

	columns := tabwriter.NewWriter(&buffer, 0, 4, 2, ' ', 0)
	if err := consoleTemplate.Execute(columns, sections); err != nil {
		output.fail(err)
		return
	}

	if err := columns.Flush(); err != nil {
		output.fail(err)
		return
	}

	_, _ = output.Write(buffer.Bytes())
}
