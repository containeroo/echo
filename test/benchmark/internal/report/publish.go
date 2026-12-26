package report

import (
	"path/filepath"

	"github.com/containeroo/echo/test/benchmark/internal/config"
)

// Publish prints a verified result and saves its JSON independently of console errors.
func (r Report) Publish(settings config.Config, output *Writer) error {
	if !r.verified() {
		return errUnverified
	}

	r.printResult(config.EffectiveReport(settings.Report, settings.Summary), output, settings.SQLWidth)
	if r.Profile != nil {
		output.Printf("Runtime profile: %s\n", filepath.Join(filepath.Dir(settings.OutputFile), r.Profile.File))
	}
	if settings.OutputFile == "" {
		return nil
	}
	if err := writeJSON(settings.OutputFile, r); err != nil {
		return err
	}
	output.Printf("JSON result: %s\n", settings.OutputFile)
	return nil
}

// printResult selects the console presentation without changing the verified report.
func (report Report) printResult(mode config.ReportMode, output *Writer, widths ...int) {
	report.PrintSummary(output)
	if mode == config.ReportCompact {
		report.PrintStatementWAL(output, widths...)
		return
	}
	if mode == config.ReportDetailed {
		report.PrintSQL(output, widths...)
		return
	}
	for i, count := range report.ReplicaAcknowledgements {
		output.Printf("Replica %d acknowledged and committed %d pings\n", i+1, count)
	}
	report.PrintDiagnostics(output, widths...)
}
