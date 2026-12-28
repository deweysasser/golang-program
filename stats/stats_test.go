package stats

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The package keeps the current backends in a global, so these tests don't run in parallel.

// udpListener collects StatsD packets.
func udpListener(t *testing.T) (addr string, lines func() []string) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	var (
		mu  sync.Mutex
		got []string
	)
	go func() {
		buf := make([]byte, 65536)
		for {
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			mu.Lock()
			got = append(got, strings.Split(string(buf[:n]), "\n")...)
			mu.Unlock()
		}
	}()
	return conn.LocalAddr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// otlpCollector records the bodies of OTLP export requests.
func otlpCollector(t *testing.T) (url string, bodies func() [][]byte) {
	t.Helper()
	var (
		mu  sync.Mutex
		got [][]byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/metrics" {
			mu.Lock()
			got = append(got, body)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1/metrics", func() [][]byte {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

func scrape(t *testing.T, addr net.Addr) string {
	t.Helper()
	resp, err := http.Get("http://" + addr.String() + "/metrics")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(body)
}

func record() {
	Count("jobs.done", 2, T("queue", "fast"))
	Gauge("queue.depth", 7)
	Gauge("balance", -3)
	Observe("job.duration", 0.25, T("queue", "fast"))
}

func TestOffByDefault(t *testing.T) {
	assert.Empty(t, *current.Load())
	record() // no backends: must not panic or block
	assert.False(t, Config{Prefix: "x"}.Enabled())
}

func TestStatsD(t *testing.T) {
	addr, lines := udpListener(t)
	r, err := Start(context.Background(), Config{Prefix: "app", StatsD: addr})
	require.NoError(t, err)
	record()
	require.NoError(t, r.Close(context.Background()))

	assert.Eventually(t, func() bool { return len(lines()) >= 5 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{
		"app.jobs.done:2|c|#queue:fast",
		"app.queue.depth:7|g",
		"app.balance:0|g", // a signed gauge is relative in StatsD: reset, then set
		"app.balance:-3|g",
		"app.job.duration:0.25|h|#queue:fast",
	}, lines())
}

// Resolving the StatsD host honors Start's context, so a stalled lookup can be
// interrupted.
func TestStatsD_DialHonorsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	r, err := Start(ctx, Config{StatsD: "statsd.example.com:8125"})
	require.Error(t, err)
	assert.Nil(t, r)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), time.Second)
}

func TestStatsD_EscapesDelimiters(t *testing.T) {
	assert.Equal(t, "a_b_c_d_e_f_g", statsdName("a:b|c@d#e,f g"))
}

func TestStatsD_SplitsPackets(t *testing.T) {
	addr, lines := udpListener(t)
	r, err := Start(context.Background(), Config{StatsD: addr})
	require.NoError(t, err)
	for range 200 {
		Count("a.counter.with.a.long.name", 1)
	}
	require.NoError(t, r.Close(context.Background()))
	assert.Eventually(t, func() bool { return len(lines()) == 200 }, 2*time.Second, 10*time.Millisecond)
}

func TestStatsD_DropsLineTooLongForAPacket(t *testing.T) {
	addr, lines := udpListener(t)
	r, err := Start(context.Background(), Config{StatsD: addr})
	require.NoError(t, err)
	Count(strings.Repeat("x", statsdMaxPacket), 1)
	Count("short", 1)
	require.NoError(t, r.Close(context.Background()))
	assert.Eventually(t, func() bool { return len(lines()) >= 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{"short:1|c"}, lines())
}

func TestCount_DropsNegative(t *testing.T) {
	addr, lines := udpListener(t)
	r, err := Start(context.Background(), Config{StatsD: addr, Prometheus: "127.0.0.1:0"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	Count("hits", 2)
	Count("hits", -1) // would panic in Prometheus
	assert.Contains(t, scrape(t, r.PrometheusAddr()), "hits_total 2")
	require.NoError(t, r.Close(context.Background()))
	assert.Eventually(t, func() bool { return len(lines()) >= 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{"hits:2|c"}, lines())
}

func TestClose_LeavesANewerStartCurrent(t *testing.T) {
	addr, lines := udpListener(t)
	old, err := Start(context.Background(), Config{Prometheus: "127.0.0.1:0"})
	require.NoError(t, err)
	r, err := Start(context.Background(), Config{StatsD: addr})
	require.NoError(t, err)
	require.NoError(t, old.Close(context.Background()))
	Count("after", 1)
	require.NoError(t, r.Close(context.Background()))
	assert.Eventually(t, func() bool { return len(lines()) >= 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{"after:1|c"}, lines())
	assert.Empty(t, *current.Load())
}

func TestPrometheus(t *testing.T) {
	r, err := Start(context.Background(), Config{Prefix: "my-app", Prometheus: "127.0.0.1:0"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	record()

	body := scrape(t, r.PrometheusAddr())
	for _, want := range []string{
		`my_app_jobs_done_total{queue="fast"} 2`,
		`my_app_queue_depth 7`,
		`my_app_balance -3`,
		`my_app_job_duration_count{queue="fast"} 1`,
		`my_app_job_duration_sum{queue="fast"} 0.25`,
		`go_goroutines`,
	} {
		assert.Contains(t, body, want)
	}
}

func TestPrometheus_DropsMismatchedUse(t *testing.T) {
	r, err := Start(context.Background(), Config{Prometheus: "127.0.0.1:0"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close(context.Background()) })

	Count("hits", 1, T("path", "/"))
	Count("hits", 1)                   // other tag keys: dropped
	Gauge("hits", 5)                   // "hits" is a gauge, "hits_total" a counter: both fine
	Observe("hits", 1, T("path", "/")) // same name as the gauge: dropped

	body := scrape(t, r.PrometheusAddr())
	assert.Contains(t, body, `hits_total{path="/"} 1`)
	assert.Contains(t, body, "hits 5")
	assert.NotContains(t, body, "hits_bucket")
}

func TestPrometheus_Close_StopsServing(t *testing.T) {
	r, err := Start(context.Background(), Config{Prometheus: "127.0.0.1:0"})
	require.NoError(t, err)
	require.NoError(t, r.Close(context.Background()))
	// Dialing the old port could reach another test's server, so check the listener.
	_, err = r.prom.listener.Accept()
	assert.ErrorIs(t, err, net.ErrClosed)
}

func TestPrometheus_Close_DropsConnectionsWhenContextEnds(t *testing.T) {
	r, err := Start(context.Background(), Config{Prometheus: "127.0.0.1:0"})
	require.NoError(t, err)
	conn, err := net.Dial("tcp", r.PrometheusAddr().String())
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = conn.Write([]byte("GET /metrics HTTP/1.1\r\n")) // a request still arriving
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.Error(t, r.Close(ctx))
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	// Closed shows as EOF or a reset (the server had unread input); a timeout means open.
	_, err = conn.Read(make([]byte, 1))
	require.Error(t, err)
	var netErr net.Error
	assert.False(t, errors.As(err, &netErr) && netErr.Timeout(), "the server must close the connection")
}

func TestCount_SilentWhenOff(t *testing.T) {
	warnedNegative.Store(false)
	Count("hits", -1) // no backends: must not warn or use up the one warning
	assert.False(t, warnedNegative.Load())
}

func TestOTLP_FlushesOnClose(t *testing.T) {
	url, bodies := otlpCollector(t)
	r, err := Start(context.Background(), Config{Prefix: "app", Version: "v1.2.3", OTLP: url})
	require.NoError(t, err)
	record()
	require.NoError(t, r.Close(context.Background()))

	all := bytes.Join(bodies(), nil)
	for _, want := range []string{"app.jobs.done", "app.queue.depth", "app.job.duration", "queue", "fast", "v1.2.3"} {
		assert.Contains(t, string(all), want)
	}
}

func TestAllBackendsInParallel(t *testing.T) {
	statsdAddr, lines := udpListener(t)
	url, bodies := otlpCollector(t)
	r, err := Start(context.Background(), Config{Prefix: "app", StatsD: statsdAddr, Prometheus: "127.0.0.1:0", OTLP: url})
	require.NoError(t, err)

	Count("jobs.done", 1)
	assert.Contains(t, scrape(t, r.PrometheusAddr()), "app_jobs_done_total 1")
	require.NoError(t, r.Close(context.Background()))

	assert.Eventually(t, func() bool { return len(lines()) == 1 }, 2*time.Second, 10*time.Millisecond)
	assert.Equal(t, "app.jobs.done:1|c", lines()[0])
	assert.Contains(t, string(bytes.Join(bodies(), nil)), "app.jobs.done")
	assert.Empty(t, *current.Load(), "Close turns recording off")
}

func TestStart_FailureEnablesNothing(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = busy.Close() })
	statsdAddr, _ := udpListener(t)

	r, err := Start(context.Background(), Config{StatsD: statsdAddr, Prometheus: busy.Addr().String()})
	require.ErrorContains(t, err, "prometheus")
	assert.Nil(t, r)
	assert.Empty(t, *current.Load())

	_, err = Start(context.Background(), Config{OTLP: "://bad"})
	assert.ErrorContains(t, err, "otlp")
	_, err = Start(context.Background(), Config{StatsD: "no-port"})
	assert.ErrorContains(t, err, "statsd")
}

func TestPromName(t *testing.T) {
	assert.Equal(t, "my_app_jobs_done", promName("my-app.jobs.done"))
	assert.Equal(t, "_9lives", promName("9lives"))
	assert.Equal(t, "a:b_c", promName("a:b c"))
}
