package program

import (
	"context"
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

	Version kong.VersionFlag `help:"Show program version and exit."`

	Hello HelloCmd `cmd:"" default:"withargs" help:"Say hello (example command: replace with your own)."`
}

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
		kong.Writers(stdout, stderr),
		kong.Exit(func(c int) { panic(exitCode(c)) }),
		kong.ShortUsageOnError(),
	)

	kctx, err := parser.Parse(args)
	parser.FatalIfErrorf(err)

	// Logging is configured by LoggingOptions.AfterApply during Parse.
	ctx = log.Logger.WithContext(ctx)
	kctx.BindTo(ctx, (*context.Context)(nil))

	log.Debug().Str("version", version()).Str("command", kctx.Command()).Msg("Starting")

	if err := kctx.Run(); err != nil {
		log.Error().Err(err).Msg("Program failed")
		return 1
	}
	return 0
}
