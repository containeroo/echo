// Package load registers the private Docker load worker command.
package load

import (
	"context"
	"io"

	"github.com/containeroo/tinyflags"

	benchload "github.com/containeroo/echo/test/benchmark/internal/load"
)

// Register adds the worker command, reserving stdout for the JSON session protocol.
func Register(root *tinyflags.Command, stdin io.Reader, stdout io.Writer) {
	command := root.Command("load", "Serve the private load protocol on stdin and stdout")
	command.NoPositional()
	command.RunFunc(func(ctx context.Context) error {
		return benchload.ServeSession(ctx, stdin, stdout)
	})
}
