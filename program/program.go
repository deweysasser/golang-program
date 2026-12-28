package program

import (
	"context"
	"fmt"
	"io"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog/log"
)

// Options is the root of the command line.
//
// Add commands as fields tagged `cmd:""`, each with its own Run method. Don't give
// Options a Run method: kong runs every Run from the selected command up to the root.
type Options struct {
	LoggingOptions `embed:""`
	StatsOptions   `embed:""`

	Version kong.VersionFlag `help:"Show program version and exit."`

	Hello HelloCmd `cmd:"" default:"withargs" help:"Say hello (example command: replace with your own)."`
}

// Exit codes follow Unix conventions. main adds 128+N when stopped by signal N.
const (
	ExitOK    = 0 // success
	ExitError = 1 // the command failed
	ExitUsage = 2 // the command line was invalid
)

// exitCode carries kong's requested exit status out of the parser; see Main.
type exitCode int

// Main parses args and runs the selected command, returning the process exit code.
//
// Program output goes to stdout, logs to stderr. ctx is passed to commands, so
// cancelling it (main does so on SIGINT/SIGTERM) asks them to stop.
func Main(ctx context.Context, args []string, stdout, stderr io.Writer) (code int) {
	// kong calls Exit for --help, --version and parse errors, then carries on parsing
	// if Exit returns. Unwind to here instead, so Main never calls os.Exit itself.
	defer func() {
		if r := recover(); r != nil {
			c, ok := r.(exitCode)
			if !ok {
				panic(r)
			}
			code = int(c)
		}
	}()

	var options Options
	parser := kong.Must(&options,
		kong.Description("A Go CLI program."),
		kong.Vars{"version": version()},
		statsVars,
		kong.Writers(stdout, stderr),
		kong.Exit(func(c int) { panic(exitCode(c)) }),
	)

	kctx, err := parser.Parse(args)
	if err != nil {
		// Report on stderr only; kong's FatalIfErrorf would print usage to stdout.
		parser.Errorf("%s", err)
		_, _ = fmt.Fprintf(stderr, "Run '%s --help' for usage.\n", parser.Model.Name)
		return ExitUsage
	}

	// Logging is configured by LoggingOptions.AfterApply during Parse.
	ctx = log.Logger.WithContext(ctx)
	kctx.BindTo(ctx, (*context.Context)(nil))

	log.Debug().Str("version", version()).Str("command", kctx.Command()).Msg("Starting")

	stopStats, err := options.startStats(ctx, parser.Model.Name)
	if err != nil {
		log.Error().Err(err).Msg("Starting metrics failed")
		return ExitError
	}
	defer stopStats()

	if err := kctx.Run(); err != nil {
		log.Error().Err(err).Msg("Program failed")
		return ExitError
	}
	return ExitOK
}
