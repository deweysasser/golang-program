package stats

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSwitchAddr(t *testing.T) {
	for value, want := range map[string]string{
		"":                "",
		"false":           "",
		"OFF":             "",
		"0":               "",
		"no":              "",
		"true":            DefaultStatsD,
		"1":               DefaultStatsD,
		"Yes":             DefaultStatsD,
		"on":              DefaultStatsD,
		"8126":            "localhost:8126",
		"metrics":         "metrics:8125",
		"metrics:9125":    "metrics:9125",
		"10.0.0.5":        "10.0.0.5:8125",
		"::1":             "[::1]:8125",
		"[::1]":           "[::1]:8125",
		"[::1]:9125":      "[::1]:9125",
		"statsd.internal": "statsd.internal:8125",
	} {
		assert.Equal(t, want, SwitchAddr(value, DefaultStatsD), "value %q", value)
	}

	assert.Equal(t, "localhost:1", SwitchAddr(" localhost:1 ", DefaultStatsD), "trims whitespace")
	assert.Equal(t, ":9464", SwitchAddr("true", DefaultPrometheus))
	assert.Equal(t, ":9100", SwitchAddr("9100", DefaultPrometheus))
	assert.Equal(t, "127.0.0.1:9464", SwitchAddr("127.0.0.1", DefaultPrometheus))
	assert.Equal(t, "0.0.0.0:8080", SwitchAddr("0.0.0.0:8080", DefaultPrometheus))
}
