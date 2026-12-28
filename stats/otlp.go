package stats

import (
	"context"
	"fmt"
	"net/url"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
)

// otlpSink exports over OTLP/HTTP (protobuf). The exporter also honors the standard
// OTEL_EXPORTER_OTLP_* variables (headers, timeout, compression, TLS), and the reader
// OTEL_METRIC_EXPORT_INTERVAL (default 60s). close flushes, so short runs still export.
type otlpSink struct {
	prefix   string
	provider *sdkmetric.MeterProvider
	meter    metric.Meter

	mu         sync.Mutex
	counters   map[string]metric.Int64Counter
	gauges     map[string]metric.Float64Gauge
	histograms map[string]metric.Float64Histogram
}

func newOTLP(ctx context.Context, endpoint, prefix, version string) (*otlpSink, error) {
	// The exporter only logs a bad URL and then sends nowhere; fail Start instead.
	if u, err := url.Parse(endpoint); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("otlp: %q is not an http(s) URL", endpoint)
	}
	exporter, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(endpoint))
	if err != nil {
		return nil, fmt.Errorf("otlp: %w", err)
	}
	attrs := []attribute.KeyValue{semconv.ServiceVersion(version)}
	if prefix != "" {
		attrs = append(attrs, semconv.ServiceName(prefix))
	}
	// Merge with the environment (OTEL_SERVICE_NAME, OTEL_RESOURCE_ATTRIBUTES), which wins.
	res, err := resource.Merge(resource.NewSchemaless(attrs...), resource.Environment())
	if err != nil {
		return nil, fmt.Errorf("otlp: %w", err)
	}
	provider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter)),
		sdkmetric.WithResource(res),
	)
	return &otlpSink{
		prefix:     prefix,
		provider:   provider,
		meter:      provider.Meter(prefix),
		counters:   map[string]metric.Int64Counter{},
		gauges:     map[string]metric.Float64Gauge{},
		histograms: map[string]metric.Float64Histogram{},
	}, nil
}

// instrument returns the cached instrument for name, creating it with create.
func instrument[T any](s *otlpSink, cache map[string]T, name string, create func(string) (T, error)) (T, bool) {
	full := join(s.prefix, ".", name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if i, ok := cache[full]; ok {
		return i, true
	}
	i, err := create(full)
	if err != nil {
		var zero T
		return zero, false
	}
	cache[full] = i
	return i, true
}

func (s *otlpSink) count(name string, n int64, tags []Tag) {
	if c, ok := instrument(s, s.counters, name, func(n string) (metric.Int64Counter, error) {
		return s.meter.Int64Counter(n)
	}); ok {
		c.Add(context.Background(), n, metric.WithAttributes(attributes(tags)...))
	}
}

func (s *otlpSink) gauge(name string, v float64, tags []Tag) {
	if g, ok := instrument(s, s.gauges, name, func(n string) (metric.Float64Gauge, error) {
		return s.meter.Float64Gauge(n)
	}); ok {
		g.Record(context.Background(), v, metric.WithAttributes(attributes(tags)...))
	}
}

func (s *otlpSink) observe(name string, v float64, tags []Tag) {
	if h, ok := instrument(s, s.histograms, name, func(n string) (metric.Float64Histogram, error) {
		return s.meter.Float64Histogram(n)
	}); ok {
		h.Record(context.Background(), v, metric.WithAttributes(attributes(tags)...))
	}
}

func (s *otlpSink) close(ctx context.Context) error {
	return s.provider.Shutdown(ctx)
}

func attributes(tags []Tag) []attribute.KeyValue {
	kv := make([]attribute.KeyValue, len(tags))
	for i, t := range tags {
		kv[i] = attribute.String(t.Key, t.Value)
	}
	return kv
}
