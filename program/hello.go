package program

import (
	"context"
	"fmt"

	"github.com/alecthomas/kong"
	"github.com/deweysasser/golang-program/stats"
	"github.com/rs/zerolog"
)

// HelloCmd is an example command. Replace it with your own.
//
// Run's parameters are injected by kong: context.Context is bound in Main, and
// *kong.Context gives access to the stdout writer and the parsed command line.
type HelloCmd struct {
	Name string `arg:"" optional:"" default:"world" help:"Who to greet."`
}

// Run greets Name on stdout. Logs go to stderr through the logger in ctx.
func (c *HelloCmd) Run(ctx context.Context, kctx *kong.Context) error {
	zerolog.Ctx(ctx).Debug().Str("name", c.Name).Msg("Greeting")
	// Metrics go to whichever backends are on (--statsd, --prometheus, --otlp-metrics).
	stats.Count("greetings", 1)
	_, err := fmt.Fprintf(kctx.Stdout, "Hello, %s!\n", c.Name)
	return err
}
