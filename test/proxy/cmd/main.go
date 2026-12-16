// Command proxy runs the disposable synthetic identity gateway.
package main

import (
	"os"

	"github.com/containeroo/echo/test/proxy/internal/server"
)

// main starts the test proxy.
func main() {
	if err := server.Run(os.Stderr); err != nil {
		os.Exit(1)
	}
}
