// Package stats records program metrics and sends them to any combination of
// StatsD, Prometheus and OpenTelemetry (OTLP).
//
// Instrument code with the package functions:
//
//	stats.Count("jobs.done", 1, stats.T("queue", q))
//	stats.Gauge("queue.depth", float64(n))
//	defer stats.Since("job.duration", time.Now())
//
// Nothing is sent, and no port is opened, until Start enables a backend; until then
// (and after Close) the functions do nothing. Every enabled backend receives every
// measurement.
//
// Names are dot-separated ("jobs.done") and get the configured prefix. Each backend
// adapts them: Prometheus replaces characters it doesn't allow with "_" and adds
// "_total" to counters. Durations are in seconds.
package stats

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"
)

// Tag is a dimension of a measurement (a Prometheus label, an OTel attribute, a
// DogStatsD tag). Keep values low-cardinality: each distinct value is a new series.
type Tag struct{ Key, Value string }

// T makes a Tag.
func T(key, value string) Tag { return Tag{Key: key, Value: value} }

// Count adds n to a counter. Counters only go up (Prometheus and OTel reject a
// decrease), so a negative n is dropped, with one warning per process; use Gauge for
// a value that goes down.
func Count(name string, n int64, tags ...Tag) {
	sinks := *current.Load()
	if len(sinks) == 0 {
		return
	}
	if n < 0 {
		if !warnedNegative.Swap(true) {
			log.Warn().Str("metric", name).Int64("value", n).
				Msg("Dropping negative counter increment: counters only go up, use a gauge")
		}
		return
	}
	for _, s := range sinks {
		s.count(name, n, tags)
	}
}

// Gauge sets a gauge to v.
func Gauge(name string, v float64, tags ...Tag) {
	for _, s := range *current.Load() {
		s.gauge(name, v, tags)
	}
}

// Observe records v in a histogram (a StatsD histogram, a Prometheus histogram, an
// OTel histogram).
func Observe(name string, v float64, tags ...Tag) {
	for _, s := range *current.Load() {
		s.observe(name, v, tags)
	}
}

// Since observes the seconds elapsed since start: defer stats.Since("op.duration", time.Now()).
func Since(name string, start time.Time, tags ...Tag) {
	Observe(name, time.Since(start).Seconds(), tags...)
}

// Config selects the backends. An empty address leaves that backend off.
type Config struct {
	Prefix  string // prepended to every name, with a "." (or "_" for Prometheus)
	Version string // reported as service.version to OTLP

	StatsD     string // host:port to send StatsD (DogStatsD tag format) over UDP
	Prometheus string // address to serve /metrics on, such as ":9090"
	OTLP       string // OTLP/HTTP metrics URL, such as http://collector:4318/v1/metrics
}

// Enabled reports whether any backend is on.
func (c Config) Enabled() bool { return c.StatsD != "" || c.Prometheus != "" || c.OTLP != "" }

// sink is one backend.
type sink interface {
	count(name string, n int64, tags []Tag)
	gauge(name string, v float64, tags []Tag)
	observe(name string, v float64, tags []Tag)
	close(ctx context.Context) error
}

var current atomic.Pointer[[]sink]

// warnedNegative is set once a negative Count has been reported.
var warnedNegative atomic.Bool

func init() { current.Store(&[]sink{}) }

// Running is the set of backends Start enabled.
type Running struct {
	sinks  []sink
	prom   *prometheusSink
	closed atomic.Bool
}

// Start enables the backends cfg names, in parallel, and makes them current. It fails
// (enabling nothing) if any backend can't start, for example when the Prometheus
// address is in use. Call Close before exiting, to flush what is buffered.
func Start(ctx context.Context, cfg Config) (*Running, error) {
	r := &Running{}
	var err error
	if cfg.StatsD != "" {
		var s sink
		if s, err = newStatsD(ctx, cfg.StatsD, cfg.Prefix); err == nil {
			r.sinks = append(r.sinks, s)
		}
	}
	if err == nil && cfg.Prometheus != "" {
		if r.prom, err = newPrometheus(cfg.Prometheus, cfg.Prefix); err == nil {
			r.sinks = append(r.sinks, r.prom)
		}
	}
	if err == nil && cfg.OTLP != "" {
		var s sink
		if s, err = newOTLP(ctx, cfg.OTLP, cfg.Prefix, cfg.Version); err == nil {
			r.sinks = append(r.sinks, s)
		}
	}
	if err != nil {
		_ = r.closeSinks(ctx)
		return nil, err
	}
	current.Store(&r.sinks)
	return r, nil
}

// PrometheusAddr is the address /metrics is served on, or nil if Prometheus is off.
func (r *Running) PrometheusAddr() net.Addr {
	if r == nil || r.prom == nil {
		return nil
	}
	return r.prom.addr()
}

// Close stops recording (unless a later Start replaced these backends), flushes
// buffered measurements (StatsD, OTLP) and stops the Prometheus server. Closing twice
// does nothing. ctx bounds how long flushing may take.
func (r *Running) Close(ctx context.Context) error {
	if r == nil || r.closed.Swap(true) {
		return nil
	}
	// Only if still current: a later Start may have replaced these backends.
	current.CompareAndSwap(&r.sinks, &[]sink{})
	return r.closeSinks(ctx)
}

func (r *Running) closeSinks(ctx context.Context) error {
	var errs []error
	for _, s := range r.sinks {
		errs = append(errs, s.close(ctx))
	}
	return errors.Join(errs...)
}

// join prefixes name with prefix and sep.
func join(prefix, sep, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + sep + name
}
