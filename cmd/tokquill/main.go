package main

import (
	"context"
	"github.com/realli07kkk/tokquill/internal/builtin"
	"github.com/realli07kkk/tokquill/internal/cli"
	"os"
	"os/signal"
	"time"
)

var checkDesktop = func() error { return nil }
var desktopEntry cli.Desktop

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	rc := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, builtin.Registry(), desktopEntry, time.Now)
	stop()
	os.Exit(rc)
}
