package harness

import "fmt"

// reportCleanup reports the outcome of the entire benchmark, including cleanup.
func (h harness) reportCleanup(err error) {
	if err != nil {
		h.progress(fmt.Sprintf("Failed (exit %d): %s", ExitCode(err), h.settings.Output))
		return
	}

	h.progress("Completed: " + h.settings.Output)
}
