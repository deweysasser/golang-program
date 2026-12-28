package program

import (
	"io"
	stdlog "log"
	"os"
	"strings"
	"time"

	"github.com/alecthomas/kong"
	"github.com/mattn/go-colorable"
	"github.com/mattn/go-isatty"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// LoggingOptions are the logging flags shared by every program built from this template.
//
// All logs go to stderr, leaving stdout for program output. In a terminal they are
// human-readable; anywhere else they are JSON laid out for the log system named by
// --log-target. Every flag has an environment variable so deployments can set it once.
type LoggingOptions struct {
	LogLevel  string `group:"Logging" enum:"trace,debug,info,warn,error" default:"info" env:"LOG_LEVEL" help:"Minimum level to log (${enum})."`
	Debug     bool   `group:"Logging" short:"d" xor:"verbosity" help:"Shorthand for --log-level=debug."`
	Quiet     bool   `group:"Logging" short:"q" xor:"verbosity" help:"Shorthand for --log-level=warn."`
	LogFormat string `group:"Logging" enum:"auto,console,json" default:"auto" env:"LOG_FORMAT" help:"Log format (${enum}). auto is console when stderr is a terminal, json otherwise."`
	LogTarget string `group:"Logging" enum:"generic,datadog,ecs,gcp,loki,otel,victoria" default:"generic" env:"LOG_TARGET" help:"JSON field layout for a log system (${enum}). generic works with systems that detect fields."`
}

// AfterApply configures logging once flags and environment variables are parsed.
// It writes to the parser's stderr so tests can capture it.
func (o *LoggingOptions) AfterApply(kctx *kong.Context) error {
	o.setup(kctx.Stderr)
	return nil
}

// level resolves --debug and --quiet, which take precedence over --log-level.
func (o *LoggingOptions) level() zerolog.Level {
	switch {
	case o.Debug:
		return zerolog.DebugLevel
	case o.Quiet:
		return zerolog.WarnLevel
	}
	l, err := zerolog.ParseLevel(o.LogLevel)
	if err != nil || o.LogLevel == "" {
		return zerolog.InfoLevel
	}
	return l
}

// useConsole reports whether logs should be human-readable rather than JSON.
func (o *LoggingOptions) useConsole(tty bool) bool {
	return o.LogFormat == "console" || (o.LogFormat != "json" && tty)
}

// setup installs the global logger. It mutates zerolog's package-level settings,
// so it must run once, before any goroutines log.
func (o *LoggingOptions) setup(w io.Writer) {
	zerolog.SetGlobalLevel(o.level())
	tty := isTerminal(w)

	if o.useConsole(tty) {
		consoleSchema.apply()
		out := w
		if f, ok := w.(*os.File); ok && tty {
			out = colorable.NewColorable(f) // translates ANSI colors on legacy Windows consoles
		}
		log.Logger = zerolog.New(zerolog.ConsoleWriter{Out: out, NoColor: !tty}).With().Timestamp().Logger()
	} else {
		s := targets[o.LogTarget]
		if s == nil {
			s = targets["generic"]
		}
		s.apply()
		log.Logger = zerolog.New(w).Hook(s)
	}

	// zerolog.Ctx returns this when a context carries no logger, instead of a disabled one.
	zerolog.DefaultContextLogger = &log.Logger

	// Send output from the standard library's log package (often used by dependencies)
	// through zerolog, so it is structured too instead of raw text on stderr.
	stdlog.SetFlags(0)
	stdlog.SetOutput(stdlogWriter{})
}

// stdlogWriter forwards standard library log output to the global zerolog logger at info level.
type stdlogWriter struct{}

func (stdlogWriter) Write(p []byte) (int, error) {
	log.Info().Str("logger", "stdlog").Msg(strings.TrimRight(string(p), "\r\n"))
	return len(p), nil
}

// isTerminal reports whether w is a terminal. Writers without a file descriptor are not.
func isTerminal(w io.Writer) bool {
	f, ok := w.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	return isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())
}

// jsonTimeFormat is RFC 3339 with milliseconds, which every supported log system parses.
const jsonTimeFormat = "2006-01-02T15:04:05.000Z07:00"

// logSchema is the JSON field layout for one log system.
type logSchema struct {
	timeFields   []string                            // timestamp written under each name, in UTC
	levelField   string                              // name of the level field
	levelValue   func(zerolog.Level) string          // nil means zerolog's names (debug, info, warn...)
	messageField string                              // name of the message field
	errorField   string                              // name of the field Err() writes
	extra        func(*zerolog.Event, zerolog.Level) // additional per-event fields
}

// apply sets zerolog's package-level field names to this schema.
func (s *logSchema) apply() {
	zerolog.LevelFieldName = s.levelField
	zerolog.MessageFieldName = s.messageField
	zerolog.ErrorFieldName = s.errorField
	zerolog.LevelFieldMarshalFunc = func(l zerolog.Level) string { return l.String() }
	if s.levelValue != nil {
		zerolog.LevelFieldMarshalFunc = s.levelValue
	}
	if s == consoleSchema {
		zerolog.TimestampFieldName = "time"
		zerolog.TimeFieldFormat = time.RFC3339
		zerolog.TimestampFunc = time.Now
		return
	}
	zerolog.TimestampFieldName = s.timeFields[0]
	zerolog.TimeFieldFormat = jsonTimeFormat
	zerolog.TimestampFunc = func() time.Time { return time.Now().UTC() }
}

// Run implements zerolog.Hook: it adds the timestamp fields and any extras to each event.
func (s *logSchema) Run(e *zerolog.Event, l zerolog.Level, _ string) {
	if l == zerolog.NoLevel {
		// zerolog writes no level field for log.Log() or WithLevel(NoLevel). Every
		// JSON line needs one, or collectors that default stderr to "error" misfile it.
		l = zerolog.InfoLevel
		e.Str(s.levelField, zerolog.LevelFieldMarshalFunc(l))
	}
	t := zerolog.TimestampFunc()
	for _, name := range s.timeFields {
		e.Time(name, t)
	}
	if s.extra != nil {
		s.extra(e, l)
	}
}

// consoleSchema restores zerolog's defaults, which ConsoleWriter expects.
var consoleSchema = &logSchema{levelField: "level", messageField: "message", errorField: "error"}

// targets maps --log-target values to their JSON layout.
//
//   - generic: superset for systems that detect fields: Datadog (timestamp, level),
//     Google Cloud (time, severity), Grafana/Loki and CloudWatch (level).
//   - datadog: reserved attributes timestamp, status, message, error.message.
//   - ecs: Elastic Common Schema logging (@timestamp, log.level, message, ecs.version).
//   - gcp: Cloud Logging structured fields (time, severity, message).
//   - loki: minimal layout for Loki/Grafana (timestamp, level, message).
//   - otel: OpenTelemetry log data model names (timestamp, severity_text, severity_number, body).
//   - victoria: VictoriaLogs native fields (_time, _msg), so no _time_field/_msg_field mapping is needed.
var targets = map[string]*logSchema{
	"generic": {
		timeFields: []string{"timestamp", "time"}, levelField: "level", messageField: "message", errorField: "error",
		extra: func(e *zerolog.Event, l zerolog.Level) { e.Str("severity", gcpSeverity(l)) },
	},
	"datadog": {
		timeFields: []string{"timestamp"}, levelField: "status", levelValue: datadogStatus,
		messageField: "message", errorField: "error.message",
	},
	"ecs": {
		timeFields: []string{"@timestamp"}, levelField: "log.level", messageField: "message", errorField: "error.message",
		extra: func(e *zerolog.Event, _ zerolog.Level) { e.Str("ecs.version", "1.6.0") },
	},
	"gcp": {
		timeFields: []string{"time"}, levelField: "severity", levelValue: gcpSeverity,
		messageField: "message", errorField: "error",
	},
	"loki": {
		timeFields: []string{"timestamp"}, levelField: "level", messageField: "message", errorField: "error",
	},
	"otel": {
		timeFields: []string{"timestamp"}, levelField: "severity_text", levelValue: otelSeverityText,
		messageField: "body", errorField: "exception.message",
		extra: func(e *zerolog.Event, l zerolog.Level) { e.Int("severity_number", otelSeverityNumber(l)) },
	},
	"victoria": {
		timeFields: []string{"_time"}, levelField: "level", messageField: "_msg", errorField: "error",
	},
}

// gcpSeverity maps to Cloud Logging LogSeverity names.
func gcpSeverity(l zerolog.Level) string {
	switch l {
	case zerolog.TraceLevel, zerolog.DebugLevel:
		return "DEBUG"
	case zerolog.WarnLevel:
		return "WARNING"
	case zerolog.ErrorLevel:
		return "ERROR"
	case zerolog.FatalLevel:
		return "CRITICAL"
	case zerolog.PanicLevel:
		return "ALERT"
	default:
		return "INFO"
	}
}

// datadogStatus maps to values Datadog's status remapper recognizes by prefix.
func datadogStatus(l zerolog.Level) string {
	switch l {
	case zerolog.TraceLevel, zerolog.DebugLevel:
		return "debug"
	case zerolog.WarnLevel:
		return "warning"
	case zerolog.ErrorLevel:
		return "error"
	case zerolog.FatalLevel:
		return "critical"
	case zerolog.PanicLevel:
		return "alert"
	default:
		return "info"
	}
}

// otelSeverityText maps to the OpenTelemetry short severity names.
func otelSeverityText(l zerolog.Level) string {
	switch l {
	case zerolog.TraceLevel:
		return "TRACE"
	case zerolog.DebugLevel:
		return "DEBUG"
	case zerolog.WarnLevel:
		return "WARN"
	case zerolog.ErrorLevel:
		return "ERROR"
	case zerolog.FatalLevel, zerolog.PanicLevel:
		return "FATAL"
	default:
		return "INFO"
	}
}

// otelSeverityNumber maps to the first SeverityNumber of each OpenTelemetry range.
func otelSeverityNumber(l zerolog.Level) int {
	switch l {
	case zerolog.TraceLevel:
		return 1
	case zerolog.DebugLevel:
		return 5
	case zerolog.WarnLevel:
		return 13
	case zerolog.ErrorLevel:
		return 17
	case zerolog.FatalLevel, zerolog.PanicLevel:
		return 21
	default:
		return 9
	}
}
