// Command compare reports differences between two verified Echo benchmark runs.
package main

import (
	"os"

	"github.com/containeroo/echo/test/benchmark/internal/compare"
)

// Version identifies the comparison tool build.
var Version = "dev"

// main runs the comparison and exits unsuccessfully on errors.
func main() {
	if err := compare.Run(os.Args[1:], Version, os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}
