package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/hardy-one/lobehub-native/internal/edge/assembly"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "lobe-core:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, output io.Writer) error {
	logger := slog.New(slog.NewTextHandler(output, nil))
	cfg, err := assembly.LoadConfigFromEnv()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}

	runtime, err := assembly.New(ctx, cfg, assembly.WithLogger(logger))
	if err != nil {
		return err
	}
	defer func() { _ = runtime.Close() }()

	listener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.Addr, err)
	}

	logger.Info("lobe-core listening", "addr", listener.Addr().String())
	if err := runtime.Serve(ctx, listener); err != nil {
		return err
	}
	logger.Info("lobe-core stopped")
	return nil
}
