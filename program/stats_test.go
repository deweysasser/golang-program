package program

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statsdServer returns a UDP address and a function that waits for the next packet.
func statsdServer(t *testing.T) (addr string, next func() string) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn.LocalAddr().String(), func() string {
		buf := make([]byte, 65536)
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
		n, _, err := conn.ReadFrom(buf)
		require.NoError(t, err)
		return string(buf[:n])
	}
}

func TestMain_StatsD(t *testing.T) {
	addr, next := statsdServer(t)
	code, stdout, _ := runMain(t, "--statsd="+addr, "hello")
	assert.Equal(t, ExitOK, code)
	assert.Equal(t, "Hello, world!\n", stdout)
	// The prefix defaults to the program name (the test binary's, here); Main
	// flushes before returning.
	assert.Equal(t, filepath.Base(os.Args[0])+".greetings:1|c", next())
}

func TestMain_StatsEnvironment(t *testing.T) {
	addr, next := statsdServer(t)
	t.Setenv("STATSD_ADDR", addr)
	t.Setenv("STATS_PREFIX", "svc")
	code, _, _ := runMain(t, "hello")
	assert.Equal(t, ExitOK, code)
	assert.Equal(t, "svc.greetings:1|c", next())
}

func TestMain_StatsStartFailure(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = busy.Close() })

	code, stdout, stderr := runMain(t, "--prometheus="+busy.Addr().String(), "--log-format", "json", "hello")
	assert.Equal(t, ExitError, code)
	assert.Empty(t, stdout, "the command doesn't run")
	assert.Contains(t, stderr, "Starting metrics failed")

	code, _, stderr = runMain(t, "--otlp-metrics=localhost:4318", "hello")
	assert.Equal(t, ExitError, code)
	assert.Contains(t, stderr, "not an http(s) URL")
}

// parseStats parses args into Options without running anything.
func parseStats(t *testing.T, args ...string) StatsOptions {
	t.Helper()
	var o Options
	parser, err := kong.New(&o, statsVars, kong.Vars{"version": "test"}, kong.Exit(func(int) { t.Fatal("exit") }))
	require.NoError(t, err)
	_, err = parser.Parse(args)
	require.NoError(t, err)
	return o.StatsOptions
}

func TestStatsSwitches(t *testing.T) {
	isolateLogging(t)
	o := parseStats(t, "--statsd", "--prometheus", "hello")
	assert.Equal(t, switchFlag("true"), o.StatsD, "bare switch")
	assert.Equal(t, switchFlag("true"), o.Prometheus, "bare switch")

	o = parseStats(t, "--statsd=metrics", "--prometheus=9100", "hello")
	assert.Equal(t, switchFlag("metrics"), o.StatsD)
	assert.Equal(t, switchFlag("9100"), o.Prometheus)

	o = parseStats(t, "hello")
	assert.Empty(t, o.StatsD, "off unless switched on")
	assert.Empty(t, o.Prometheus, "off unless switched on")

	t.Setenv("STATSD_ADDR", "true")
	t.Setenv("PROMETHEUS_LISTEN", "false")
	o = parseStats(t, "hello")
	assert.Equal(t, switchFlag("true"), o.StatsD)
	assert.Equal(t, switchFlag("false"), o.Prometheus)
}
