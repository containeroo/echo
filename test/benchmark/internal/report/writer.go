package report

import (
	"fmt"
	"io"
	"sync"
)

// Writer serializes formatted output and retains the first write error.
type Writer struct {
	output io.Writer  // Destination for report output.
	mu     sync.Mutex // Protects the destination and first write error.
	err    error      // First encountered write error.
}

// NewWriter creates an error-aware writer for a single report or benchmark run.
func NewWriter(output io.Writer) *Writer {
	return &Writer{
		output: output,
	}
}

// Write forwards bytes until the first write failure and retains that error.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.err != nil {
		return 0, w.err
	}

	n, err := w.output.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}

	w.err = err
	return n, err
}

// Printf writes formatted output and retains any write error for Err.
func (w *Writer) Printf(format string, args ...any) {
	// Write retains the error, so the caller only needs to check Err once.
	_, _ = fmt.Fprintf(w, format, args...)
}

// Println writes a line and retains any write error for Err.
func (w *Writer) Println(args ...any) {
	_, _ = fmt.Fprintln(w, args...)
}

// Err returns the first write error, if any.
func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// fail retains a rendering error just like an output error.
func (w *Writer) fail(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err == nil {
		w.err = err
	}
}
