package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/RavaniRoshan/maintai/internal/control"
)

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return control.RunCLI(ctx, args, stdout, stderr)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
