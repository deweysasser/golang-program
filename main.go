package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/deweysasser/golang-program/program"
)

func main() {
	ctx, cancel := context.WithCancelCause(context.Background())

	// The first SIGINT/SIGTERM cancels the context so commands can clean up.
	// Handling is then reset, so a second signal kills the process.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-signals
		signal.Reset(os.Interrupt, syscall.SIGTERM)
		cancel(signalError{sig})
	}()

	code := program.Main(ctx, os.Args[1:], os.Stdout, os.Stderr)
	status := exitStatus(context.Cause(ctx), code)
	cancel(nil) // os.Exit skips defers
	os.Exit(status)
}

// signalError records which signal cancelled the context.
type signalError struct{ sig os.Signal }

func (e signalError) Error() string { return "received " + e.sig.String() }

// exitStatus reports 128+N, the Unix convention, when signal N interrupted a
// failing command. A command that finished successfully despite the signal keeps 0.
func exitStatus(cause error, code int) int {
	var se signalError
	if code == program.ExitOK || !errors.As(cause, &se) {
		return code
	}
	if n, ok := se.sig.(syscall.Signal); ok {
		return 128 + int(n)
	}
	return code
}
