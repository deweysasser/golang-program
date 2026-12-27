package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/deweysasser/golang-program/program"
)

func main() {
	// The first SIGINT/SIGTERM cancels the context so commands can clean up.
	// stop() then restores default handling, so a second signal kills the process.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)

	code := program.Main(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
