package program

import (
	"context"
	"time"

	"github.com/alecthomas/kong"
	"github.com/rs/zerolog"

	"github.com/deweysasser/golang-program/stats"
)

// StatsOptions turns on metrics backends. Each is off unless its switch is set, and
// any number can be on at once. Commands record metrics with the stats package.
//
// --statsd and --prometheus work bare, with their conventional addresses, or with a
// value after "=". Their env vars take an address or true/false.
type StatsOptions struct {
	StatsD      switchFlag `name:"statsd" env:"STATSD_ADDR" group:"Metrics" help:"Send metrics to StatsD over UDP (DogStatsD tags): to ${statsd_default}, or --statsd=HOST[:PORT]."`
	Prometheus  switchFlag `name:"prometheus" env:"PROMETHEUS_LISTEN" group:"Metrics" help:"Serve Prometheus metrics at /metrics on ${prometheus_default}, or --prometheus=[HOST:]PORT. For long-running programs."`
	OTLPMetrics string     `name:"otlp-metrics" env:"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT" placeholder:"URL" group:"Metrics" help:"Export metrics over OTLP/HTTP to this URL (e.g. http://localhost:4318/v1/metrics)."`
	StatsPrefix string     `name:"stats-prefix" env:"STATS_PREFIX" placeholder:"PREFIX" group:"Metrics" help:"Prefix for metric names (default: the program name)."`
}

// statsVars fills ${statsd_default} and ${prometheus_default} in the help.
var statsVars = kong.Vars{"statsd_default": stats.DefaultStatsD, "prometheus_default": stats.DefaultPrometheus}

// switchFlag is a flag that can be given bare (--statsd, value "true") or with a value
// (--statsd=host:port, or from its env var). stats.SwitchAddr interprets the value.
type switchFlag string

// Decode takes the value after "=" or from the env var, if any; bare means "true".
func (f *switchFlag) Decode(ctx *kong.DecodeContext) error {
	if ctx.Scan.Peek().Type == kong.FlagValueToken {
		*f = switchFlag(ctx.Scan.Pop().String())
	} else {
		*f = "true"
	}
	return nil
}

// IsBool lets the flag be given without a value.
func (*switchFlag) IsBool() bool { return true }

// statsFlushTimeout bounds how long exiting waits to flush metrics.
const statsFlushTimeout = 5 * time.Second

// startStats enables the backends the options name; the returned stop flushes them.
func (o *StatsOptions) startStats(ctx context.Context, programName string) (stop func(), err error) {
	prefix := o.StatsPrefix
	if prefix == "" {
		prefix = programName
	}
	cfg := stats.Config{
		Prefix:     prefix,
		Version:    version(),
		StatsD:     stats.SwitchAddr(string(o.StatsD), stats.DefaultStatsD),
		Prometheus: stats.SwitchAddr(string(o.Prometheus), stats.DefaultPrometheus),
		OTLP:       o.OTLPMetrics,
	}
	if !cfg.Enabled() {
		return func() {}, nil
	}
	running, err := stats.Start(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return func() {
		// Flush even when ctx was cancelled by a signal.
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), statsFlushTimeout)
		defer cancel()
		if err := running.Close(flushCtx); err != nil {
			zerolog.Ctx(ctx).Warn().Err(err).Msg("Flushing metrics failed")
		}
	}, nil
}
