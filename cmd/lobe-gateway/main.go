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

	"github.com/hardy-one/lobehub-native/internal/gateway/assembly"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "lobe-gateway:", err)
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

	httpListener, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen HTTP on %s: %w", cfg.Addr, err)
	}
	defer func() { _ = httpListener.Close() }()

	grpcListener, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen gRPC on %s: %w", cfg.GRPCAddr, err)
	}
	defer func() { _ = grpcListener.Close() }()

	logger.Info("lobe-gateway listening",
		"http_addr", httpListener.Addr().String(),
		"grpc_addr", grpcListener.Addr().String(),
	)
	if err := runtime.Serve(ctx, httpListener, grpcListener); err != nil {
		return err
	}
	logger.Info("lobe-gateway stopped")
	return nil
}
