# echoctl

[echoctl](https://github.com/containeroo/echoctl) is the command-line client for Echo. Use it to monitor scheduled jobs and scripts without writing reporting logic yourself, or to manage API-owned resources declaratively. It runs on Linux and macOS (amd64 and arm64) and is released separately from the Echo server.

## Installation

Download the archive for your operating system and architecture from the [echoctl releases](https://github.com/containeroo/echoctl/releases), verify it against the published `checksums.txt`, extract it and place the `echoctl` executable on your `PATH`.

To build from source, install Go 1.27 or newer and GNU Make:

```sh
git clone https://github.com/containeroo/echoctl.git
cd echoctl
make build
```

The executable is written to `bin/echoctl`. Use that path directly or install the binary on your `PATH`.

```sh
echoctl --version
echoctl --help
```

## Monitor a job

Create a [signal](../guides/signal.md) in Echo and copy its ping URL. For a secured signal, provide its ping token through the environment from your secret store. Replace the example URL with your own.

```sh
export ECHOCTL__PING_URL=https://echo.example.com/ping/backup
echoctl run -- /usr/local/bin/backup.sh
```

Echoctl reports the start and completion of the command, forwards its output and preserves its exit status. Optional automatic heartbeats, explicit progress messages, success summaries and captured failure diagnostics support more advanced execution monitoring. See [Reporting and execution monitoring](reporting.md) for connection options, manual reports and retry behavior.

## Manage resources

Use `validate`, `plan`, `apply` and `export` to manage groups, signals, receivers and secrets through the REST API. These commands use [management API tokens](../guides/api-tokens.md), not signal ping tokens. See [Declarative configuration](declarative.md) for the manifest format, local state, recovery and explicit pruning. Echo's [deployment-managed YAML](../administration/resource-configuration.md) is a separate configuration mechanism.

## Further reading

- [Reporting and execution monitoring](reporting.md): commands, connection flags and reliability.
- [Declarative configuration](declarative.md): resource management through the REST API.
- [Go SDK](../reference/go-sdk.md): integrate reporting directly into Go applications.
- [REST API](../reference/api.md): integrate Echo with other tools.
- [echoctl repository](https://github.com/containeroo/echoctl): source code, releases and development instructions.
