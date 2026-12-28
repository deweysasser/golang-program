# golang-program

A template repository for creating Go CLI utility programs with batteries included.

## Overview

This is a template project that provides all the boilerplate needed to quickly build a Go CLI utility. 
Instead of setting up CLI parsing, logging, build systems, and Docker configurations from scratch, 
you can clone this template and immediately start writing your actual program logic.

[rust-program](https://github.com/deweysasser/rust-program) is the Rust counterpart. The two templates
have the same logging flags and environment variables, `--log-target` layouts, exit codes and release
process, so deployments configure them the same way. Rust additions: `--log-level` also accepts
tracing directives (`info,my_crate::db=debug`) and falls back to `RUST_LOG`, and JSON logs carry the
emitting module (`target`, or that target's equivalent field). Keep shared behavior in step: a change to it belongs in both.

## Features

- **CLI Argument Parsing** - Using [Kong](https://github.com/alecthomas/kong) with struct tags for clean, declarative CLI definitions
- **Structured Logging** - [Zerolog](https://github.com/rs/zerolog) on stderr: human-readable in a terminal, JSON elsewhere, with field layouts for Datadog, Elastic (ECS), Google Cloud, Loki, OpenTelemetry and VictoriaLogs
- **Metrics** - One API (`stats.Count`, `Gauge`, `Observe`) sending to StatsD, Prometheus and OpenTelemetry (OTLP), each off until its switch is set, any number at once
- **Version Management** - Automatic version embedding from git tags via linker flags
- **Build System** - Makefile with targets for building, testing, packaging, and Docker images
- **Cross-Platform** - Windows and Unix support with proper color terminal handling
- **Docker Support** - Multi-stage builds using distroless base images
- **Testing Setup** - `program.Main` takes its args and writers as parameters, so tests run the whole CLI in-process
- **Graceful Shutdown** - SIGINT/SIGTERM cancel the `context.Context` passed to commands
- **Context Integration** - Logger carried in the context; command `Run` methods get dependencies injected by Kong

## Getting Started

### Using This Template

1. **Clone or fork this repository**
   ```bash
   git clone https://github.com/deweysasser/golang-program your-project-name
   cd your-project-name
   ```

2. **Update the module and import paths** to match your new repository
   ```bash
   make update-repo NEWREPO=github.com/yourusername/your-project-name
   ```
   Or, if you've already set the git origin remote, it will auto-detect:
   ```bash
   make update-repo
   ```
   This updates `go.mod`, `main.go`, `.chglog/config.yml`, and any other `.go` files that reference the template module path.

3. **Build and run**
   ```bash
   make
   ./your-project-name --help
   ```

### Adding Your Program Logic

Commands live in `program/`. The template ships one example, `HelloCmd` in `program/hello.go`,
which runs when no command is named. Replace it with your own:

```go
type ProcessCmd struct {
    Input   string        `arg:"" type:"existingfile" help:"File to process."`
    Timeout time.Duration `default:"30s" help:"Give up after this long."`
}

func (c *ProcessCmd) Run(ctx context.Context, kctx *kong.Context) error {
    logger := zerolog.Ctx(ctx)          // logs go to stderr
    logger.Info().Str("input", c.Input).Msg("Processing")
    fmt.Fprintln(kctx.Stdout, "done")   // program output goes to stdout
    return nil
}
```

and register it in `Options` in `program/program.go`:

```go
type Options struct {
    LoggingOptions `embed:""`
    Version kong.VersionFlag `help:"Show program version and exit."`

    Process ProcessCmd `cmd:"" default:"withargs" help:"Process a file."`
}
```

- `default:"withargs"` makes a command run when none is named; drop it once you have several.
- Don't add a `Run` method to `Options`. Kong calls every `Run` from the selected command up
  to the root, so a root `Run` would also run after every command.
- Watch `ctx.Done()` in long-running work: it is cancelled on SIGINT/SIGTERM. A second signal
  kills the process.

### Exit Codes

Unix conventions: `0` success, `1` the command returned an error, `2` invalid command line
(message on stderr, nothing on stdout), `128+N` when signal N interrupted a command that then
failed (`130` for Ctrl-C, `143` for SIGTERM). Use `program.ExitOK`, `ExitError` and `ExitUsage`.

### Dependency Injection

Kong injects `Run` parameters by type. `Main` binds `context.Context` (carrying the logger),
and Kong supplies `*kong.Context` (for `Stdout`, `Stderr` and the parsed command line) and
pointers to the parsed command structs, including `*Options`. Bind more in `Main` with
`kctx.Bind(...)` or `kctx.BindTo(...)`.

### Keeping up to date with this template

You can use this template projects as "inheritance" by adding it as a remote and pulling changes.  
Git is quite good at merging, and this even allows you to make changes to files defined in the template
without worrying about your changes being lost.

```bash
git remote add template https://github.com/deweysasser/golang-program
git fetch template
git pull template main
```

## Building

### Local Build
```bash
make                    # Build the binary
make install            # Install to $GOPATH/bin
make test               # Run tests
make vet                # Run go vet
```

### Docker Build
```bash
make image              # Build Docker image
docker run your-project-name --help
```

### Versioning

Version is automatically determined from git:
```bash
make VERSION=v1.2.3     # Override version
make                    # Uses git describe --tags --always --dirty
```

## Testing

`program.Main(ctx, args, stdout, stderr)` returns the exit code instead of exiting, so tests
run the whole CLI in-process and inspect its output (see `program/program_test.go`).
Logging tests change process-wide zerolog settings; call `isolateLogging(t)` and don't run
them in parallel. Run with:
```bash
make test
go test -v ./...                    # All tests with verbose output
go test -v ./... -run TestName      # Single test
```

## CI/CD and Releases

This project includes three GitHub Actions workflows. **Nothing is published (images, release
binaries) unless lint and the tests on Linux, macOS and Windows pass.** Actions are pinned by commit SHA,
downloaded tools are verified by checksum, and each job's token has only the permissions it needs.

### Checks (`.github/workflows/checks.yaml`)

Runs on pull requests from forks (a same-repo branch is already checked by Build), is called by Build and Release, and can be run on demand:
- Checks formatting (`gofmt`), runs `make vet` and builds the binary
- Runs the tests on Linux, macOS, and Windows

### Build (`.github/workflows/build.yaml`)

Runs on every push to any branch:
- Runs Checks
- After they pass, builds and pushes a Docker image to GHCR tagged `branch-<name>`, so
  branch builds can't overwrite release tags

### Release (`.github/workflows/release.yml`)

Triggered by pushing a `v*` tag:
- First rejects tags that aren't versions (`v1.2.3`, `v1.2.3-rc.1`); nothing is built or published for them
- Runs Checks; nothing below runs unless they pass
- Builds cross-platform binaries (linux/darwin/windows x amd64/arm64) and packages them as zip files
- Builds and pushes a Docker image to GHCR tagged with the version and, for
  non-prerelease tags, `latest` and `stable`
- Generates release notes for the tagged version from Conventional Commits and creates a GitHub
  Release with the zip artifacts (a draft prerelease for `-rc.` tags)

The Docker image is a static binary on `gcr.io/distroless/static:nonroot`: no shell, non-root user.

### Creating a Release

Tag a commit with a version and push the tag:
```bash
git tag v1.0.0
git push origin v1.0.0
```

The release workflow handles everything automatically — building binaries, creating the Docker image, and publishing the GitHub Release.

## Logging

Logs go to **stderr**; stdout is left for program output. Every flag has an environment
variable, so a deployment can set logging once for all programs.

| Flag | Env | Default | |
|---|---|---|---|
| `--log-level` | `LOG_LEVEL` | `info` | `trace`, `debug`, `info`, `warn`, `error` |
| `-d`, `--debug` | | | Shorthand for `--log-level=debug` |
| `-q`, `--quiet` | | | Shorthand for `--log-level=warn` |
| `--log-format` | `LOG_FORMAT` | `auto` | `console` in a terminal, `json` otherwise |
| `--log-target` | `LOG_TARGET` | `generic` | JSON field layout, below |

**Console** (stderr is a terminal):
```
3:45PM DBG Starting command=hello version=v1.0.0
```

**JSON** (anything else). Timestamps are UTC with millisecond precision. Because every line is
structured and carries its level, collectors that treat stderr as errors (Datadog, Google
Cloud) use the level field instead. Output from Go's standard `log` package is routed
through zerolog, so dependencies that use it emit JSON too.

| `--log-target` | Time | Level | Message | Error | Notes |
|---|---|---|---|---|---|
| `generic` | `timestamp`, `time` | `level`, `severity` | `message` | `error` | Works with systems that detect fields: Datadog, Google Cloud, Loki/Grafana, CloudWatch |
| `datadog` | `timestamp` | `status` | `message` | `error.message` | Datadog reserved and standard attributes |
| `ecs` | `@timestamp` | `log.level` | `message` | `error.message` | Elastic Common Schema; adds `ecs.version` |
| `gcp` | `time` | `severity` | `message` | `error` | Cloud Logging special fields |
| `loki` | `timestamp` | `level` | `message` | `error` | Minimal; Grafana detects `level` |
| `otel` | `timestamp` | `severity_text`, `severity_number` | `body` | `exception.message` | OpenTelemetry log data model names; map them in the collector's `filelog` receiver |
| `victoria` | `_time` | `level` | `_msg` | `error` | VictoriaLogs native fields; no `_time_field`/`_msg_field` needed |

```json
{"level":"info","command":"hello","timestamp":"2026-01-02T15:04:05.000Z","time":"2026-01-02T15:04:05.000Z","severity":"INFO","message":"Starting"}
```

Log messages and field names are written as-is in console format, so keep them constant and
put untrusted data in field values, which are quoted.

## Metrics

Record metrics with the `stats` package. Every backend that is on receives every measurement;
with none on, the calls do nothing.
Counters only go up: a negative `Count` is dropped with a warning (use a gauge).

```go
stats.Count("jobs.done", 1, stats.T("queue", q))
stats.Gauge("queue.depth", float64(n))
defer stats.Since("job.duration", time.Now()) // a histogram, in seconds
```

| Flag | Env | Backend |
|---|---|---|
| `--statsd[=HOST[:PORT]]` | `STATSD_ADDR` | StatsD over UDP, DogStatsD tags (`name:1\|c\|#queue:fast`); default `localhost:8125` |
| `--prometheus[=[HOST:]PORT]` | `PROMETHEUS_LISTEN` | Serves `/metrics`; default `:9464`. For long-running programs |
| `--otlp-metrics=URL` | `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` | OTLP/HTTP, e.g. `http://localhost:4318/v1/metrics` |
| `--stats-prefix=PREFIX` | `STATS_PREFIX` | Prefix for every name; default the program name |

`--statsd` and `--prometheus` work bare, with the conventional address, or with a value after
`=` (`--statsd=metrics-host`, `--prometheus=9100`); a missing host or port is filled from the
default. Their env vars take the same values or `true`/`false` (`STATSD_ADDR=true`).
8125 is the port every StatsD daemon and agent listens on. Prometheus has no default port for
applications (its own server uses 9090), so 9464, the port of OpenTelemetry's Prometheus
exporter, is used.

- Nothing is sent and no port is opened unless a switch is set. Each one that is set runs alongside the others.
- If a backend can't start (port in use, bad URL), the program exits 1 before running the command.
- StatsD and OTLP are buffered and flushed on exit, so short-lived programs still deliver.
  OTLP also exports every `OTEL_METRIC_EXPORT_INTERVAL` (default 60s), and honors the standard
  `OTEL_EXPORTER_OTLP_*` variables (headers, TLS, compression) and `OTEL_SERVICE_NAME`/`OTEL_RESOURCE_ATTRIBUTES`.
- Names are dot-separated and prefixed: `golang-program.jobs.done` in StatsD and OTLP,
  `golang_program_jobs_done_total` in Prometheus (counters get `_total`).
- Prometheus fixes a metric's labels at first use; later uses of that name with other tag keys are dropped, with a warning.
- Keep tag values low-cardinality: each distinct value is a separate series.

## Project Structure

```
.
├── main.go                    # Entry point: signal handling, calls program.Main
├── program/
│   ├── program.go            # Options (root of the CLI) and Main
│   ├── hello.go              # Example command: replace with your own
│   ├── logging.go            # Logging flags and log-target layouts
│   ├── stats.go              # Metrics flags
│   ├── version.go            # Version variable (set at build time)
│   └── *_test.go             # Tests
├── stats/                     # Metrics API and the StatsD, Prometheus and OTLP backends
├── Makefile                   # Build targets
├── Dockerfile                 # Multi-stage Docker build
└── go.mod                     # Dependencies
```

## Dependencies

- [Kong](https://github.com/alecthomas/kong) - Command-line parser with struct tags
- [Zerolog](https://github.com/rs/zerolog) - Fast, structured logging
- [Prometheus client](https://github.com/prometheus/client_golang) - Prometheus `/metrics`
- [OpenTelemetry Go](https://github.com/open-telemetry/opentelemetry-go) - OTLP metrics export
- [Testify](https://github.com/stretchr/testify) - Testing assertions
- [go-colorable](https://github.com/mattn/go-colorable) - Cross-platform colored output
- [go-isatty](https://github.com/mattn/go-isatty) - Terminal detection

## License

Update with your license information.
