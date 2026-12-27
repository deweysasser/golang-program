package program

import (
	"bytes"
	"encoding/json"
	"errors"
	stdlog "log"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoggingOptions_Level(t *testing.T) {
	tests := []struct {
		name string
		opts LoggingOptions
		want zerolog.Level
	}{
		{"default", LoggingOptions{LogLevel: "info"}, zerolog.InfoLevel},
		{"unset", LoggingOptions{}, zerolog.InfoLevel},
		{"log-level", LoggingOptions{LogLevel: "error"}, zerolog.ErrorLevel},
		{"trace", LoggingOptions{LogLevel: "trace"}, zerolog.TraceLevel},
		{"debug overrides log-level", LoggingOptions{LogLevel: "error", Debug: true}, zerolog.DebugLevel},
		{"quiet overrides log-level", LoggingOptions{LogLevel: "debug", Quiet: true}, zerolog.WarnLevel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.opts.level())
		})
	}
}

func TestLoggingOptions_UseConsole(t *testing.T) {
	tests := []struct {
		format string
		tty    bool
		want   bool
	}{
		{"auto", true, true},
		{"auto", false, false},
		{"console", false, true},
		{"json", true, false},
	}
	for _, tt := range tests {
		o := LoggingOptions{LogFormat: tt.format}
		assert.Equal(t, tt.want, o.useConsole(tt.tty), "format=%s tty=%v", tt.format, tt.tty)
	}
}

// logEvents sets up JSON logging for target and returns the parsed info and warn events.
func logEvents(t *testing.T, target string) (info, warn map[string]any) {
	t.Helper()
	isolateLogging(t)
	var buf bytes.Buffer
	o := LoggingOptions{LogLevel: "info", LogFormat: "auto", LogTarget: target}
	o.setup(&buf)

	log.Info().Err(errors.New("boom")).Str("key", "value").Msg("hello")
	log.Warn().Msg("careful")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 2, buf.String())
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &info), lines[0])
	require.NoError(t, json.Unmarshal([]byte(lines[1]), &warn), lines[1])
	return info, warn
}

// TestTargets pins each target's JSON layout. Time fields are checked for format,
// then removed so the rest can be compared exactly.
func TestTargets(t *testing.T) {
	tests := []struct {
		target     string
		timeFields []string
		info       map[string]any
		warn       map[string]any
	}{
		{
			target:     "generic",
			timeFields: []string{"timestamp", "time"},
			info:       map[string]any{"level": "info", "severity": "INFO", "message": "hello", "error": "boom", "key": "value"},
			warn:       map[string]any{"level": "warn", "severity": "WARNING", "message": "careful"},
		},
		{
			target:     "datadog",
			timeFields: []string{"timestamp"},
			info:       map[string]any{"status": "info", "message": "hello", "error.message": "boom", "key": "value"},
			warn:       map[string]any{"status": "warning", "message": "careful"},
		},
		{
			target:     "ecs",
			timeFields: []string{"@timestamp"},
			info:       map[string]any{"log.level": "info", "message": "hello", "error.message": "boom", "ecs.version": "1.6.0", "key": "value"},
			warn:       map[string]any{"log.level": "warn", "message": "careful", "ecs.version": "1.6.0"},
		},
		{
			target:     "gcp",
			timeFields: []string{"time"},
			info:       map[string]any{"severity": "INFO", "message": "hello", "error": "boom", "key": "value"},
			warn:       map[string]any{"severity": "WARNING", "message": "careful"},
		},
		{
			target:     "loki",
			timeFields: []string{"timestamp"},
			info:       map[string]any{"level": "info", "message": "hello", "error": "boom", "key": "value"},
			warn:       map[string]any{"level": "warn", "message": "careful"},
		},
		{
			target:     "otel",
			timeFields: []string{"timestamp"},
			info:       map[string]any{"severity_text": "INFO", "severity_number": float64(9), "body": "hello", "exception.message": "boom", "key": "value"},
			warn:       map[string]any{"severity_text": "WARN", "severity_number": float64(13), "body": "careful"},
		},
		{
			target:     "victoria",
			timeFields: []string{"_time"},
			info:       map[string]any{"level": "info", "_msg": "hello", "error": "boom", "key": "value"},
			warn:       map[string]any{"level": "warn", "_msg": "careful"},
		},
	}

	tested := map[string]bool{}
	for _, tt := range tests {
		tested[tt.target] = true
		t.Run(tt.target, func(t *testing.T) {
			info, warn := logEvents(t, tt.target)
			for _, event := range []map[string]any{info, warn} {
				for _, name := range tt.timeFields {
					requireUTCMillis(t, event, name)
					delete(event, name)
				}
			}
			assert.Equal(t, tt.info, info)
			assert.Equal(t, tt.warn, warn)
		})
	}

	for name := range targets {
		assert.True(t, tested[name], "target %q has no layout test", name)
	}
}

func requireUTCMillis(t *testing.T, event map[string]any, field string) {
	t.Helper()
	s, ok := event[field].(string)
	require.True(t, ok, "missing time field %q in %v", field, event)
	ts, err := time.Parse(jsonTimeFormat, s)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(s, "Z"), "%s=%s is not UTC", field, s)
	assert.WithinDuration(t, time.Now(), ts, time.Minute)
	assert.Regexp(t, `\.\d{3}Z$`, s, "millisecond precision")
}

// TestTargets_NoLevelEventsGetALevel covers log.Log() and WithLevel(NoLevel): zerolog
// writes no level field for them, but every JSON line must carry one, or collectors
// that default stderr to "error" would misfile them.
func TestTargets_NoLevelEventsGetALevel(t *testing.T) {
	for name, schema := range targets {
		t.Run(name, func(t *testing.T) {
			isolateLogging(t)
			var buf bytes.Buffer
			o := LoggingOptions{LogLevel: "info", LogFormat: "json", LogTarget: name}
			o.setup(&buf)

			log.Log().Msg("no level")

			var event map[string]any
			require.NoError(t, json.Unmarshal(buf.Bytes(), &event), buf.String())
			want := "info"
			if schema.levelValue != nil {
				want = schema.levelValue(zerolog.InfoLevel)
			}
			assert.Equal(t, want, event[schema.levelField], "level field %q in %v", schema.levelField, event)
		})
	}
}

// TestTargetsMatchFlagEnum keeps the --log-target enum and the targets map in step.
func TestTargetsMatchFlagEnum(t *testing.T) {
	field, ok := reflect.TypeOf(LoggingOptions{}).FieldByName("LogTarget")
	require.True(t, ok)
	enum := strings.Split(field.Tag.Get("enum"), ",")

	var names []string
	for name := range targets {
		names = append(names, name)
	}
	sort.Strings(enum)
	sort.Strings(names)
	assert.Equal(t, names, enum)
}

func TestLevelMappings(t *testing.T) {
	levels := []zerolog.Level{zerolog.TraceLevel, zerolog.DebugLevel, zerolog.InfoLevel, zerolog.WarnLevel,
		zerolog.ErrorLevel, zerolog.FatalLevel, zerolog.PanicLevel, zerolog.NoLevel}

	var gcp, datadog, otelText []string
	var otelNum []int
	for _, l := range levels {
		gcp = append(gcp, gcpSeverity(l))
		datadog = append(datadog, datadogStatus(l))
		otelText = append(otelText, otelSeverityText(l))
		otelNum = append(otelNum, otelSeverityNumber(l))
	}

	assert.Equal(t, []string{"DEBUG", "DEBUG", "INFO", "WARNING", "ERROR", "CRITICAL", "ALERT", "INFO"}, gcp)
	assert.Equal(t, []string{"debug", "debug", "info", "warning", "error", "critical", "alert", "info"}, datadog)
	assert.Equal(t, []string{"TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL", "FATAL", "INFO"}, otelText)
	assert.Equal(t, []int{1, 5, 9, 13, 17, 21, 21, 9}, otelNum)
}

func TestSetup_RedirectsStandardLog(t *testing.T) {
	isolateLogging(t)
	var buf bytes.Buffer
	o := LoggingOptions{LogLevel: "info", LogFormat: "json", LogTarget: "generic"}
	o.setup(&buf)

	stdlog.Println("from a dependency")

	var event map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &event), buf.String())
	assert.Equal(t, "from a dependency", event["message"])
	assert.Equal(t, "info", event["level"])
	assert.Equal(t, "stdlog", event["logger"])
}

func TestSetup_LevelFilters(t *testing.T) {
	isolateLogging(t)
	var buf bytes.Buffer
	o := LoggingOptions{Quiet: true, LogFormat: "json", LogTarget: "generic"}
	o.setup(&buf)

	log.Info().Msg("hidden")
	log.Warn().Msg("shown")

	assert.NotContains(t, buf.String(), "hidden")
	assert.Contains(t, buf.String(), "shown")
}

func TestIsTerminal(t *testing.T) {
	assert.False(t, isTerminal(&bytes.Buffer{}), "no file descriptor")

	f, err := os.Create(filepath.Join(t.TempDir(), "log"))
	require.NoError(t, err)
	defer f.Close()
	assert.False(t, isTerminal(f), "regular file")

	null, err := os.Open(os.DevNull)
	require.NoError(t, err)
	defer null.Close()
	assert.False(t, isTerminal(null), "null device is a character device but not a terminal")
}
