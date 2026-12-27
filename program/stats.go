package program

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/deweysasser/golang-program/stats"
)

// StatsOptions turns on metrics backends. Each is off unless its address is set, and
// any number can be on at once. Commands record metrics with the stats package.
type StatsOptions struct {
	StatsD      string `name:"statsd" env:"STATSD_ADDR" placeholder:"HOST:PORT" group:"Metrics" help:"Send metrics to this StatsD server over UDP (DogStatsD tags)."`
	Prometheus  string `name:"prometheus" env:"PROMETHEUS_LISTEN" placeholder:"ADDR" group:"Metrics" help:"Serve Prometheus metrics on this address (e.g. :9090) at /metrics. For long-running programs."`
	OTLPMetrics string `name:"otlp-metrics" env:"OTEL_EXPORTER_OTLP_METRICS_ENDPOINT" placeholder:"URL" group:"Metrics" help:"Export metrics over OTLP/HTTP to this URL (e.g. http://localhost:4318/v1/metrics)."`
	StatsPrefix string `name:"stats-prefix" env:"STATS_PREFIX" placeholder:"PREFIX" group:"Metrics" help:"Prefix for metric names (default: the program name)."`
}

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
		StatsD:     o.StatsD,
		Prometheus: o.Prometheus,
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
