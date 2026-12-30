package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/jax-novita/novi-team/internal/cli"
)

var version = "0.2.1-dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Execute(ctx, os.Args[1:], os.Stdout, os.Stderr, version)
	stop()
	os.Exit(code)
}
