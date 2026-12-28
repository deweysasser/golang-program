package stats

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog/log"
)

// prometheusSink serves /metrics. Metrics are created on first use; a metric's label
// names are fixed by its first use, and a later use with other tag keys is dropped
// (and logged once), because Prometheus requires one label set per metric.
type prometheusSink struct {
	prefix   string
	registry *prometheus.Registry
	server   *http.Server
	listener net.Listener

	mu      sync.Mutex
	metrics map[string]*promMetric
}

type promMetric struct {
	labels    []string
	counter   *prometheus.CounterVec
	gauge     *prometheus.GaugeVec
	histogram *prometheus.HistogramVec
	warned    bool
}

func newPrometheus(addr, prefix string) (*prometheusSink, error) {
	// Listen now, so a bad or busy address fails Start instead of a goroutine.
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("prometheus: %w", err)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{Registry: reg}))
	s := &prometheusSink{
		prefix:   prefix,
		registry: reg,
		listener: l,
		metrics:  map[string]*promMetric{},
		server:   &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second},
	}
	go func() {
		if err := s.server.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error().Err(err).Msg("Prometheus server stopped")
		}
	}()
	log.Debug().Str("address", l.Addr().String()).Msg("Serving Prometheus metrics on /metrics")
	return s, nil
}

func (s *prometheusSink) addr() net.Addr { return s.listener.Addr() }

func (s *prometheusSink) count(name string, n int64, tags []Tag) {
	if m, values := s.metric(name+"_total", "counter", tags); m != nil {
		m.counter.WithLabelValues(values...).Add(float64(n))
	}
}

func (s *prometheusSink) gauge(name string, v float64, tags []Tag) {
	if m, values := s.metric(name, "gauge", tags); m != nil {
		m.gauge.WithLabelValues(values...).Set(v)
	}
}

func (s *prometheusSink) observe(name string, v float64, tags []Tag) {
	if m, values := s.metric(name, "histogram", tags); m != nil {
		m.histogram.WithLabelValues(values...).Observe(v)
	}
}

// metric returns the metric for name, creating it on first use, and the label values
// in its label order; nil if the tags don't match its labels or it can't be registered.
func (s *prometheusSink) metric(name, kind string, tags []Tag) (*promMetric, []string) {
	full := promName(join(s.prefix, "_", name))
	labels := make([]string, len(tags))
	byLabel := make(map[string]string, len(tags))
	for i, t := range tags {
		labels[i] = promName(t.Key)
		byLabel[labels[i]] = t.Value
	}
	slices.Sort(labels)

	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.metrics[full]
	if m == nil {
		m = &promMetric{labels: labels}
		var c prometheus.Collector
		switch kind {
		case "counter":
			m.counter = prometheus.NewCounterVec(prometheus.CounterOpts{Name: full, Help: "Counter " + name}, labels)
			c = m.counter
		case "gauge":
			m.gauge = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: full, Help: "Gauge " + name}, labels)
			c = m.gauge
		default:
			m.histogram = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: full, Help: "Histogram " + name}, labels)
			c = m.histogram
		}
		if err := s.registry.Register(c); err != nil {
			log.Warn().Err(err).Str("metric", full).Msg("Dropping metric Prometheus can't register")
			m = &promMetric{warned: true}
		}
		s.metrics[full] = m
	}
	kindOK := (kind == "counter" && m.counter != nil) || (kind == "gauge" && m.gauge != nil) ||
		(kind == "histogram" && m.histogram != nil)
	if !kindOK || !slices.Equal(m.labels, labels) {
		if !m.warned {
			m.warned = true
			log.Warn().Str("metric", full).Strs("labels", m.labels).Strs("got", labels).
				Msg("Dropping Prometheus measurements whose type or tag keys differ from the metric's first use")
		}
		return nil, nil
	}
	values := make([]string, len(labels))
	for i, l := range labels {
		values[i] = byLabel[l]
	}
	return m, values
}

// close stops the server gracefully, or at once if ctx ends first: either way the
// listener is closed when close returns.
func (s *prometheusSink) close(ctx context.Context) error {
	if err := s.server.Shutdown(ctx); err != nil {
		return errors.Join(err, s.server.Close())
	}
	return nil
}

// promName maps a name to Prometheus' [a-zA-Z_:][a-zA-Z0-9_:]*.
func promName(s string) string {
	var b strings.Builder
	if s != "" && s[0] >= '0' && s[0] <= '9' {
		b.WriteByte('_')
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == ':':
		default:
			r = '_'
		}
		b.WriteRune(r)
	}
	return b.String()
}
