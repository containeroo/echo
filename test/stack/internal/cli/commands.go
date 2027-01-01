// Package cli registers and dispatches test stack commands.
package cli

import (
	"github.com/containeroo/echo/test/internal/fixture"
	"github.com/containeroo/echo/test/stack/internal/app"

	"github.com/containeroo/tinyflags"
)

// commands registers the stack lifecycle and fixture operations.
func commands() *tinyflags.Command {
	root := tinyflags.NewCommand("echo-test-stack", tinyflags.ContinueOnError).RequireCommand()

	registerBuild(root)
	registerRemoveImage(root)
	registerUp(root)
	registerDown(root, "down", "Remove a test stack", false)
	registerLogs(root)
	registerSQL(root)
	registerSeed(root)
	registerDemoUp(root)
	registerDown(root, "demo-down", "Remove an isolated demo and its images", true)

	return root
}

// registerBuild builds the images and emits their shared tag on stdout.
func registerBuild(root *tinyflags.Command) {
	command := root.Command("build", "Build the test images")
	command.NoPositional()

	command.RunFunc(app.Build)
}

// registerRemoveImage removes a previously built test image and its proxy.
func registerRemoveImage(root *tinyflags.Command) {
	command := root.Command("image-rm", "Remove the test images")
	command.NoPositional()

	image := command.String("image", "", "Test image tag").Required().Value()

	command.Run(app.RemoveImage, image)
}

// registerUp starts a stack and prints its connection information as JSON.
func registerUp(root *tinyflags.Command) {
	command := root.Command("up", "Start a disposable test stack")
	command.NoPositional()

	path := stateFlag(command)
	image := command.String("image", "", "Test image tag").Required().Value()
	ports := command.String("ports-directory", "", "Shared port allocation directory").Required().Value()
	mode := command.Enum("auth-mode", "local", "Authentication mode", "local", "proxy", "oidc").Value()
	registration := command.Bool("registration", true, "Allow user registration").Value()

	command.Run(app.Up, path, image, ports, mode, registration)
}

// registerDown binds the two cleanup operations to the same implementation.
func registerDown(root *tinyflags.Command, name, description string, remove bool) {
	command := root.Command(name, description)
	command.NoPositional()

	command.Run(app.Down, stateFlag(command), remove)
}

// registerLogs reads diagnostic logs from a persisted stack.
func registerLogs(root *tinyflags.Command) {
	command := root.Command("logs", "Print recent container logs")
	command.NoPositional()

	command.Run(app.Logs, stateFlag(command))
}

// registerSQL executes SQL against the selected disposable database.
func registerSQL(root *tinyflags.Command) {
	command := root.Command("sql", "Execute SQL against a test database")
	command.NoPositional()

	path := stateFlag(command)
	statement := command.String("statement", "", "SQL statement").Required().Value()

	command.Run(app.ExecuteSQL, path, statement)
}

// registerSeed binds the deterministic browser fixture options.
func registerSeed(root *tinyflags.Command) {
	command := root.Command("seed", "Seed an existing disposable stack")
	command.NoPositional()

	path := stateFlag(command)
	options := fixture.RegisterFlags(command.FlagSet, fixture.Minimal, false)

	command.Run(app.SeedStack, path, options)
}

// registerDemoUp binds the isolated development profile and receiver destination.
func registerDemoUp(root *tinyflags.Command) {
	command := root.Command("demo-up", "Start and seed an isolated demo")
	command.NoPositional()

	path := stateFlag(command)
	options := fixture.RegisterFlags(command.FlagSet, fixture.Demo, true)
	receiver := command.String("receiver-url", "", "Optional demo webhook destination").Env("DEMO_RECEIVER_URL").Value()

	command.Run(app.DemoUp, path, options, receiver)
}

// stateFlag requires an explicit ownership file for stack operations.
func stateFlag(command *tinyflags.Command) *string {
	return command.String("state", "", "Stack state file").Required().Value()
}
