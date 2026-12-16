// Command stack manages disposable test stacks and shared seed profiles.
package main

import (
	"context"
	"os"

	"github.com/containeroo/echo/test/stack/internal/cli"
)

// main reports failures after the command has released its resources.
func main() {
	if err := cli.Run(context.Background(), os.Args[1:], os.Stderr); err != nil {
		os.Exit(1)
	}
}
