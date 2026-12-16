package report

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
)

// writeFunc adapts a function to io.Writer for testing.
type writeFunc func([]byte) (int, error)

// Write delegates to the supplied function.
func (f writeFunc) Write(p []byte) (int, error) {
	return f(p)
}

func TestWriter(t *testing.T) {
	t.Parallel()

	t.Run("formats output", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		writer := NewWriter(&output)
		writer.Printf("Count: %d\n", 2)
		writer.Println("done")

		if _, err := io.WriteString(writer, "raw\n"); err != nil {
			t.Fatal(err)
		}

		if err := writer.Err(); err != nil {
			t.Fatal(err)
		}

		if got := output.String(); got != "Count: 2\ndone\nraw\n" {
			t.Fatalf("unexpected output: %q", got)
		}
	})

	t.Run("retains first failure", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("output failed")
		calls := 0
		writer := NewWriter(writeFunc(func(p []byte) (int, error) {
			calls++
			if calls == 1 {
				return len(p), nil
			}
			return 1, failure
		}))
		writer.Println("first")
		writer.Printf("second: %d", 2)
		writer.Println("third")

		n, err := writer.Write([]byte("fourth"))
		if n != 0 || !errors.Is(err, failure) || !errors.Is(writer.Err(), failure) || calls != 2 {
			t.Fatalf("unexpected result: n=%d err=%v stored=%v calls=%d", n, err, writer.Err(), calls)
		}
	})

	t.Run("detects short writes", func(t *testing.T) {
		t.Parallel()
		writer := NewWriter(writeFunc(func(p []byte) (int, error) {
			return len(p) - 1, nil
		}))
		writer.Println("truncated")
		if !errors.Is(writer.Err(), io.ErrShortWrite) {
			t.Fatal(writer.Err())
		}
	})

	t.Run("serializes concurrent writes", func(t *testing.T) {
		t.Parallel()
		var output bytes.Buffer
		writer := NewWriter(&output)
		var workers sync.WaitGroup
		for i := range 10 {
			workers.Go(func() {
				writer.Printf("%d\n", i)
			})
		}
		workers.Wait()

		if err := writer.Err(); err != nil {
			t.Fatal(err)
		}

		for i := range 10 {
			if bytes.Count(output.Bytes(), []byte(fmt.Sprintf("%d\n", i))) != 1 {
				t.Fatalf("missing or duplicated line: %d", i)
			}
		}
	})
}
