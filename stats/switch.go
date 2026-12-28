package stats

import (
	"net"
	"strings"
)

// Addresses a bare switch (--statsd, --prometheus) uses.
const (
	// DefaultStatsD is where StatsD daemons and agents (etsy statsd, DogStatsD,
	// Telegraf) listen by default.
	DefaultStatsD = "localhost:8125"
	// DefaultPrometheus is the port of OpenTelemetry's Prometheus exporter: Prometheus
	// has no default for applications, and its own server uses 9090. All interfaces,
	// so a Prometheus server elsewhere (or outside a container) can scrape it.
	DefaultPrometheus = ":9464"
)

// SwitchAddr turns a backend switch's value into an address:
//   - "", false, 0, no, off: off ("")
//   - true, 1, yes, on: def
//   - a port number: def's host with that port
//   - a host without a port: that host with def's port
//   - host:port: as is
func SwitchAddr(value, def string) string {
	v := strings.TrimSpace(value)
	switch strings.ToLower(v) {
	case "", "false", "0", "no", "off":
		return ""
	case "true", "1", "yes", "on":
		return def
	}
	defHost, defPort, _ := net.SplitHostPort(def)
	if isPort(v) {
		return net.JoinHostPort(defHost, v)
	}
	if _, _, err := net.SplitHostPort(v); err == nil {
		return v
	}
	return net.JoinHostPort(strings.Trim(v, "[]"), defPort)
}

func isPort(s string) bool {
	if s == "" || len(s) > 5 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
