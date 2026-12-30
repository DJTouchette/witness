# Witness

Witness picks the tests a code change needs, and works out the commands to run them.

It follows your import graph and git history, using [Recon](https://github.com/djtouchette/recon) as its index, then reads your real manifests (`go.mod`, `package.json`, `.csproj` and so on) to build the commands. When it can't show that a selection covers the change, it says so and falls back to whole suites rather than quietly passing.

It works on its own, and it is built into [Rivet](https://github.com/djtouchette/rivet) as the `witness.*` MCP tools.

## Install

```bash
go install github.com/djtouchette/witness/cmd/witness@latest
```

This needs Go 1.25+ and a C compiler. Prebuilt binaries are on the [releases page](https://github.com/djtouchette/witness/releases). Rivet users don't need a separate install.

## Usage

```bash
witness select                          # rank tests for uncommitted changes
witness select path/to/file.go          # ...or for specific files
witness select --since main             # ...or for a whole branch
witness select --staged                 # ...or for staged changes

witness select --format plan            # the commands, as JSON
witness select --format exec            # the commands, as shell lines

witness run --since main                # select, then run the tests
witness run --since main -- -race       # pass extra arguments to the runner
```

**`select` never runs anything. `run` does**, and exits with the test runner's exit code, so it can be used directly in CI.

> In Rivet, the MCP tool called `witness.run` only *returns* the commands (it is `select --format exec`). The shell command `rivet witness run` does run them.

## How tests are chosen

| Signal | Meaning |
|--------|---------|
| `changed-test` | The test file itself changed |
| `direct-test` | The test belongs to the changed file |
| `import` | The test reaches the changed file through imports (shown as `import-1hop`, `import-2hop`) |
| `co-change` | Git history shows the two change together |
| `hotspot-risk` | Raises the score when the changed code is risky |

Tests that are closer in the import graph score higher. The index refreshes on every run, so tests, files and imports added since the last run are included. For a deleted file, Witness uses its last committed content to find the tests that covered it, and still treats the deletion as a coverage gap.

C# is linked by the type names files use and by project references, because `using` directives don't say which file is needed.

### Tuning

| Flag | Default | Effect |
|------|---------|--------|
| `--depth` | 2 | How many import steps to follow (0 = direct tests only) |
| `--max` | 50 | Most tests to return (0 = no limit) |
| `--min-score` | 0.1 | Drops weaker matches |
| `--co-change-min` | 2 | How often files must change together to count |
| `--fan-out-cap` | 100 | Doesn't walk through files with more importers than this |
| `--kind`, `--signals`, `--exclude` | | Filter the results |

## When the selection isn't proof

**An empty list does not mean nothing needs testing.** The JSON `summary` names what went unaccounted for:

| Field | Meaning |
|-------|---------|
| `unmapped` | Changed files no selected test covers |
| `not_indexed` | Files Witness couldn't see |
| `analysis_error` | The index itself had a problem |
| `truncated`, `filtered` | Tests dropped by `--max` or by your filters |
| `diagnostics` | Unresolved imports, failed parses, skipped high-fan-out files |

`--fallback` decides what happens when coverage can't be shown:

- `full` (default): run the whole owning suites.
- `fail`: exit non-zero.
- `none`: use the partial selection anyway. This suits a pre-commit hook, where a docs change shouldn't run everything.

If some changed files are covered and others aren't, that alone doesn't trigger the fallback. Pass `--require-coverage` to make every uncovered file count.

Even with no reported gaps, selection is a heuristic. Links made at runtime (reflection, HTTP routes, shared tables) are invisible to it, so keep a full test run somewhere in your pipeline.

## Plans

`--format plan` is the format for machines. Its schema is [`schemas/test-plan-v1.json`](schemas/test-plan-v1.json).

```json
{
  "schema_version": 1,
  "root": "/checkout",
  "status": "ready",
  "coverage": "selection",
  "selection": { "changed_files": ["..."], "tests": ["..."], "summary": {} },
  "commands": [
    {
      "argv": ["go", "test", "./internal/orders/..."],
      "cwd": ".",
      "language": "go",
      "reason": "selected tests under validated owning manifest"
    }
  ],
  "diagnostics": []
}
```

| `status` | Meaning |
|----------|---------|
| `ready` | Every command was worked out. It does **not** mean tests passed |
| `incomplete` | Something has no known owner or runner. The exit code is non-zero |
| `no_changes` | The diff was empty |
| `no_tests` | Only docs or assets changed |

`coverage` is `selection` (narrowed to some tests), `suites` (whole suites) or `unknown`.

Run **every** command, each from `root/cwd`, and fail if any of them fails. Run `argv` directly rather than joining it with spaces.

## Supported stacks

| Stack | What runs |
|-------|-----------|
| Go, Python, Ruby, Elixir, JVM | The selected tests, or the owning module's suite when there are gaps |
| JavaScript, TypeScript | Vitest, Jest or Playwright, from the nearest package and its config, using your package manager |
| .NET | `dotnet test` for each affected test project, with a `--filter` for the affected C# classes when that is safe |
| Rust | `cargo test` for the owning manifest and the crates that depend on it |
| PHP, Dart, Swift | Whole suites |

Planning only reads files. It never runs a package manager, a JS config, MSBuild or a build target. [Planner limits](docs/planner-corrections.md) covers the detailed rules.

## Project configuration

If detection gets your repo wrong, add a `.witness.json` at the Git root:

```json
{
  "schema_version": 1,
  "suites": [
    {
      "name": "web-unit",
      "paths": ["web/src/**", "web/package.json"],
      "tests": ["web/tests/**"],
      "cwd": "web",
      "argv": ["yarn", "run", "vitest", "run"]
    }
  ]
}
```

- Files matching a suite use that suite instead of detection, and every matching suite runs.
- `exclude` narrows one suite. An excluded file still needs another owner.
- `"fallback": "fail"` marks a suite that a person must run.
- Invalid configuration fails the plan.

See the [configuration examples](docs/project-configuration.md) and the [schema](schemas/witness-config-v1.json).

For a one-off override, `--test-cmd "go test -race"` replaces the detected command and appends the selected paths.

## Go library

```go
w, err := witness.New(".")
if err != nil {
	return err
}
defer w.Close()

selection, err := w.Select([]string{"internal/orders/handler.go"}, witness.DefaultOptions())
if err != nil {
	return err
}
plan, err := w.Plan(selection) // check plan.Status before using plan.Commands
```

The package is `github.com/djtouchette/witness/pkg/witness`. `SelectStaged` and `SelectSince` match the CLI flags, and `Run` executes a selection. To add the CLI to another cobra program, use `pkg/embedded`.

## Development

```bash
make build
make test
make e2e      # end-to-end tests, verbose
make golden   # rewrite golden files after an intended change; read the diff
make vet
```

The .NET end-to-end tests are opt-in and need an SDK and NuGet:

```bash
WITNESS_DOTNET=$(which dotnet) go test ./internal/e2e -run AgainstDotnet
```

`witness audit <cases.json> --root <dir>` checks expected selections and plans against real repositories without running any tests. Sample cases are in `audits/`.

Selection quality depends on Recon, so Recon fixes arrive by moving its version in `go.mod`. Rivet pins a Witness version in the same way.

## License

MIT
