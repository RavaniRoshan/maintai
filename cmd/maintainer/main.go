package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/RavaniRoshan/maintai/internal/control"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	code := control.RunCLI(ctx, os.Args[1:], os.Stdout, os.Stderr)
	os.Exit(code)
}
