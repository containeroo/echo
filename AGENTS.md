# Working on Echo

These preferences apply throughout this repository. Follow the user's current request when it changes a default below.

## Working together

- Use ProjectAtlas to locate the relevant code, callers and tests. Check the live source before editing. Refresh a stale index. For work spanning Echo and echoctl, check both repositories and their shared contract.
- When the user says “let’s discuss”, explain the tradeoffs and give a recommendation. Wait for a decision before editing. When asked to implement, make the changes directly in the local checkout and verify them.
- Check Git status and both staged and unstaged diffs first. Preserve the user's work and staging choices. Keep unrelated cleanup separate.
- Apply the `no-ai-slop` skill to every change. Review documentation, UI copy, comments and commit messages. If the skill is unavailable, use the writing rules below.
- Keep updates brief. Report what changed, which checks passed, what remains unverified and any assumptions that affect the result. Give exact commands for reproducing benchmarks or completing blocked steps.

## Code organization

- Group code by responsibility. Keep related types, constants and helpers together. Split files when responsibilities diverge. Choose filenames that describe the implementation.
- Keep HTTP parsing and response handling in endpoints, domain rules in services and persistence in PostgreSQL repositories. Keep startup wiring in bootstrap code.
- Prefer the Go standard library and existing project packages. Check what the pinned versions of tinyflags, appkit, httpkit and notifykit already support before adding wrappers or dependencies.
- Use tinyflags for subcommands, environment variables, validation and defaults. Use its secret type for sensitive flags. Keep credentials out of logs, errors, command output, examples and test artifacts.
- Prefer direct parsing to regular expressions when the format is simple. Avoid speculative abstractions and compatibility paths. For a breaking change, confirm the intended migration and update callers, examples and tests together.

## Go and SQL

- Use early returns. Avoid `else` and `else if` after a branch that returns. Give complex conditions a named predicate that explains the decision.
- Group statements into logical steps with blank lines. Keep a fallible call and its error check together, followed by a blank line before the success path.
- Give meaningful limits, sizes, durations and protocol values named constants near the top of the file that owns them. Include units in names when the type does not express them. Keep obvious local values inline.
- Write a concise Go doc comment for every non-test function and method. Document types, struct fields, package variables and constants. Explain the contract, units, ownership or reason for a constraint. Avoid repeating the name or copying an embedded type's documentation into every use.
- Format nontrivial SQL as readable multiline statements. Bind values as parameters. Keep transaction boundaries, lock order and rollback behavior clear.
- Run gofmt on changed Go files. Keep changes focused and remove dead code and unused helpers.

## Tests

- Put tests beside the implementation. Match filenames, for example `run.go` and `run_test.go`. Put application-wide scenarios in `app_test.go` when they exercise the application as a whole.
- Prefer named `t.Run` cases over slices of test cases. Make independent scenarios independently runnable. Use `t.Parallel()` when fixtures and process state are isolated.
- Use testify `require` for prerequisites and `assert` for independent observations. Name fixtures by role, such as `ingestionURL` and `managementURL`, instead of relying on positions like `addresses[0]`.
- Add regression coverage for fixes. Exercise real boundaries in integration tests. Use disposable PostgreSQL for database behavior, Playwright for browser flows and Hookglass for webhook capture and configurable responses where available.
- Never reset the regular development database to run a test. Use isolated fixtures and clean up only resources created by the run.

## Echo behavior and UI

- Preserve the distinction between accepted requests and durable commits. A successful ping acknowledgement requires a PostgreSQL commit. Check concurrency, retries, retention and failure paths when changing ingestion.
- Keep application, ingestion, status and management listeners distinct. Management exposes `/healthz`, `/readyz` and `/metrics`. Respect URL prefixes and configured public URLs.
- Check combined and split deployments when changing startup, migrations, readiness or worker coordination. Explain write locks, rollout implications and recovery steps for expensive schema or retention changes.
- Reuse existing editors, dialogs, styles, icons and interaction patterns. Keep spacing, typography and controls consistent. Give icon-only buttons accessible names and show validation errors beside the affected fields.
- Check changed UI flows in a browser when possible. Update Playwright coverage and the screenshot workflow when user-visible changes affect documented screens.

## Writing and documentation

- Lead with the action or result. Use plain language and concrete examples. Remove generic introductions, marketing claims, repeated summaries and comments that narrate the next line. Preserve operational caveats and precise technical terms.
- Keep each Markdown paragraph or list item on one source line. Keep the root README concise and link to detailed guides. Use Mermaid for architecture and sequence diagrams. Mark non-copyable code blocks with `copy=false` where supported.
- Update relevant docs, CLI help, API schemas, configuration examples and deployment manifests alongside behavior changes. Distinguish server-managed YAML from echoctl manifests. Check examples against the current parser.
- Publish only verified measurements. Include duration, topology, workload, relevant limits and reproduction commands. Distinguish target rate, actual starts, acknowledgements, commits and drain time. Label historical results when defaults change.

## Verification and Git

Choose checks that exercise the change. Start with focused tests and expand for changes that cross packages or services.

| Change                             | Checks                                                                                    |
| ---------------------------------- | ----------------------------------------------------------------------------------------- |
| Go, TypeScript or benchmark runner | `make test`, `make lint`                                                                  |
| Documentation                      | `make build-docs`                                                                         |
| PostgreSQL or concurrency          | `make test-reliability`                                                                   |
| Browser behavior                   | `make test-e2e`, plus `make screenshots` when screenshots change                          |
| Full suite                         | `make check-all`                                                                          |
| Performance                        | `make benchmark-performance` for sustained runs, `make benchmark-burst` for fixed windows |

- Review the final diff and run `git diff --check`. Distinguish mock harness checks from live Docker runs. Report blocked checks accurately.
- Use Conventional Commits with a concise imperative subject and a useful scope. Keep independent changes in separate commits. A request for a commit message alone calls for a suggestion.
- When asked to commit, verify the resulting hashes and working tree. Push, merge, tag or release only when authorized.
