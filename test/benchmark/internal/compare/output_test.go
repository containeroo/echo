package compare

import (
	"errors"
	"testing"
)

// failingOutput counts rejected writes to a broken destination.
type failingOutput struct {
	err   error // Error returned by each write.
	calls int   // Number of attempted writes.
}

// Write records and rejects the write.
func (w *failingOutput) Write([]byte) (int, error) {
	w.calls++
	return 0, w.err
}

func TestCompareOutputFailure(t *testing.T) {
	t.Parallel()
	failure := errors.New("output unavailable")
	output := &failingOutput{err: failure}

	if err := Compare(output, verifiedFixture(100), verifiedFixture(200)); !errors.Is(err, failure) {
		t.Fatalf("expected output error, got %v", err)
	}

	if output.calls != 1 {
		t.Fatalf("expected one attempted write, got %d", output.calls)
	}
}
