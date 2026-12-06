# Contributing

Thanks for your interest. Bug reports, provider compatibility results (especially from Windows) and small focused pull requests are welcome.

## Principles

SkillHub aims to stay a small, dependable personal tool. Changes should keep it that way:

- **Standard library first.** A new dependency needs a strong reason.
- **One binary, no runtime services.** No database, container or language runtime.
- **No polling.** Sync is driven by the event stream, reconnects and explicit commands.
- **Never touch what SkillHub does not own.** Provider changes go through the ownership ledger.
- **Simple over general.** Avoid abstractions until a second real use appears.

## Development

Requires Go 1.22 or newer. Git is needed only for the import tests.

```sh
go test ./...            # unit and integration tests (real HTTP servers, temp dirs)
go test -race ./...      # what CI runs
go vet ./...
gofmt -l .               # must print nothing
sh scripts/release.sh    # cross-compile every release target into dist/
```

The integration tests in `integration_test.go` start real registries and daemons on loopback ports with temporary homes, so they need no external setup.

## Code map

| File | Responsibility |
| --- | --- |
| `main.go` | CLI parsing, command dispatch, `serve`, `status`, `doctor` and exit codes |
| `registry.go` | Registry state, HTTP API, preconditions and the SSE stream |
| `client.go` | HTTP client, manifest reconciliation, downloads and the daemon loop |
| `providers.go` | Provider entries, ownership ledger and journaled replacement |
| `archive.go` | tar.gz packing and unpacking, path safety and frontmatter validation |
| `stage.go` | Drafts: `create`, `edit`, `import`, `validate` and `publish` |
| `setup.go` | Onboarding: `setup`, `invite`, `join` and self-`update` from GitHub Releases |
| `scripts/install.sh`, `scripts/install.ps1` | Release installers (attached to every GitHub release) |
| `config.go` | Configuration, tokens and provider path resolution |
| `files.go` | Atomic writes, locks and safe directory checks |
| `platform_*.go`, `service_*.go` | OS-specific links, renames, locks and startup integration |
| `builtin/skill-creator/` | The bundled skill (Apache-2.0, adapted from OpenAI's skill-creator). The whole directory is embedded in the binary. Registries refresh an unmodified copy automatically, so edits here reach users on upgrade. |

See [docs/architecture.md](docs/architecture.md) for how the pieces fit together.

## Pull requests

- Open an issue first for anything larger than a bug fix.
- Add or update tests for behavior changes. Security-sensitive paths (archives, providers, auth) need tests that cover the failure cases.
- Update the documentation in the same pull request when behavior or commands change.
- Add a line under "Unreleased" in [CHANGELOG.md](CHANGELOG.md).

By contributing, you agree that your contributions are licensed under the [MIT License](LICENSE).
