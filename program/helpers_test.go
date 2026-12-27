package program

import (
	"bytes"
	"context"
	stdlog "log"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// isolateLogging restores the process-wide logging state that setup mutates.
// Tests that use it must not run in parallel.
func isolateLogging(t *testing.T) {
	t.Helper()
	var (
		logger     = log.Logger
		level      = zerolog.GlobalLevel()
		ctxLogger  = zerolog.DefaultContextLogger
		timeName   = zerolog.TimestampFieldName
		levelName  = zerolog.LevelFieldName
		msgName    = zerolog.MessageFieldName
		errName    = zerolog.ErrorFieldName
		levelFunc  = zerolog.LevelFieldMarshalFunc
		timeFormat = zerolog.TimeFieldFormat
		timeFunc   = zerolog.TimestampFunc
		stdOut     = stdlog.Writer()
		stdFlags   = stdlog.Flags()
	)
	t.Cleanup(func() {
		log.Logger = logger
		zerolog.SetGlobalLevel(level)
		zerolog.DefaultContextLogger = ctxLogger
		zerolog.TimestampFieldName = timeName
		zerolog.LevelFieldName = levelName
		zerolog.MessageFieldName = msgName
		zerolog.ErrorFieldName = errName
		zerolog.LevelFieldMarshalFunc = levelFunc
		zerolog.TimeFieldFormat = timeFormat
		zerolog.TimestampFunc = timeFunc
		stdlog.SetOutput(stdOut)
		stdlog.SetFlags(stdFlags)
	})
}

// runMain runs Main with captured output and isolated logging state.
func runMain(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	isolateLogging(t)
	var out, errOut bytes.Buffer
	code = Main(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}
