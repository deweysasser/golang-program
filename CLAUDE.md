# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

This is a template project for creating simple Go CLI utilities. It provides boilerplate for CLI parsing, logging, and building so development can focus on the actual program logic.

## Common Commands

Build the program:
```bash
make
# or
make compile
```

Run tests:
```bash
make test
# or
go test -v ./...
```

Run a single test:
```bash
go test -v ./... -run TestName
```

Lint/vet code:
```bash
make vet
```

Build Docker image:
```bash
make image
```

Install locally:
```bash
make install
```

Install development tools (staticcheck, go-critic, gosec):
```bash
make tools
```

## Architecture

### Entry point (main.go)

`main()` only sets up signal handling (first SIGINT/SIGTERM cancels the context, a second
kills) and calls `program.Main(ctx, os.Args[1:], os.Stdout, os.Stderr)`, then exits with its code.

### Program package (program/)

- **program.go**: `Options` is the CLI root: embedded `LoggingOptions`, `kong.VersionFlag`,
  and commands (`cmd:""` fields). It must not have a `Run` method: kong runs every `Run`
  from the selected command up to the root. `Main` builds the parser with injected writers
  and a `kong.Exit` that panics with `exitCode` (recovered in `Main`), so it never calls
  `os.Exit` and is fully testable. Parse errors are reported on stderr only (not via
  `FatalIfErrorf`, which prints usage to stdout). Exit codes are Unix: 0, 1 error, 2 usage,
  128+N for signal N (computed in main.go `exitStatus`).
  `Main` binds `context.Context` carrying the logger.
- **hello.go**: example command (`default:"withargs"`); template users replace it.
- **logging.go**: `LoggingOptions` (`--log-level`, `-d/--debug`, `-q/--quiet`,
  `--log-format`, `--log-target`, each with an env var). `AfterApply` writes logs to the
  parser's stderr: console when stderr is a TTY, else JSON. `targets` maps each
  `--log-target` (generic, datadog, ecs, gcp, loki, otel, victoria) to a `logSchema` that
  sets zerolog's global field names and adds fields via a hook. Standard `log` output is
  redirected into zerolog.
- **stats.go**: `StatsOptions` (`--statsd`, `--prometheus`, `--otlp-metrics`, `--stats-prefix`,
  each with an env var). `Main` starts the enabled backends after parsing (failure exits 1)
  and flushes them on return.
- **version.go**: `Version` is set by the Makefile linker flag; `version()` falls back to
  build info for `go install`.

Logs go to stderr, program output to stdout. Logging setup mutates zerolog package globals.

### Stats package (stats/)

`Count`/`Gauge`/`Observe`/`Since` fan out to the current backends, held in a package-global
atomic pointer (empty = no-op). `Start` enables backends from a `Config` (all or none);
`Running.Close` resets to none and flushes. Backends: statsd.go (buffered UDP, DogStatsD tags),
prometheus.go (own registry and HTTP server; metrics created on first use, label set fixed then),
otlp.go (OTel SDK, OTLP/HTTP, periodic reader). Tests touch the global, so they are not parallel.

### Build System

The Makefile dynamically determines the program name from the directory name. Version info is
embedded during builds. Docker builds use a multi-stage process with distroless base images.
`make tools` must be rerun after a Go upgrade (tools built with an older Go cannot load the new stdlib).

### Testing

- testify `assert`/`require`.
- `runMain(t, args...)` runs the whole CLI in-process and returns exit code, stdout, stderr.
- `isolateLogging(t)` saves and restores zerolog/stdlog globals; tests using it must not be parallel.
- `TestTargets` pins every log target's JSON layout; adding a target requires a case there.

### Dependencies

- **alecthomas/kong**: CLI parsing with struct tags
- **rs/zerolog**: structured logging
- **prometheus/client_golang**, **go.opentelemetry.io/otel** (sdk/metric, otlpmetrichttp): metrics backends
- **mattn/go-colorable**: Windows color terminal support
- **mattn/go-isatty**: terminal detection

### Lint

pre-commit runs go-fmt, go-vet, gosec, staticcheck and gocritic. gocritic's `sloppyTypeAssert`
is disabled because it misfires with `go 1.27` in go.mod.

# Development process
- all new features should be done on a feature branch and merged via PR
- After creating a PR, observe the GHA builds and make sure they pass. If they fail, fix the issue and push to the branch until they pass.
- always request a review from copilot when creating the PR
