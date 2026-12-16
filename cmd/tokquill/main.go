package main

import (
	"context"
	"github.com/realli07kkk/tokquill/internal/builtin"
	"github.com/realli07kkk/tokquill/internal/cli"
	"os"
	"os/signal"
	"time"
)

var desktop cli.Desktop

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	rc := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, builtin.Registry(), desktop, time.Now)
	stop()
	os.Exit(rc)
}
