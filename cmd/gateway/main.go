package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/chiranjeet-baruah/inference-gateway/internal/config"
	"github.com/chiranjeet-baruah/inference-gateway/internal/handler"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("gateway configuration failed", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signalCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer context.AfterFunc(signalCtx, func() {
		// Restore default signal handling before starting the drain.
		stop()
		cancel()
	})()
	if err := run(ctx, cfg); err != nil {
		slog.Error("gateway failed", "error", err)
		os.Exit(1)
	}
}

func newServer(lifecycle context.Context) *http.Server {
	return &http.Server{
		// Withdrawal happens on cancellation, before run starts draining.
		Handler:           handler.New(func() bool { return lifecycle.Err() == nil }),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    http.DefaultMaxHeaderBytes,
	}
}

func run(ctx context.Context, cfg config.Config) error {
	if ctx.Err() != nil {
		return nil
	}
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		// net.Listen errors may include the raw address, even if it is a misplaced secret.
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, syscall.EADDRINUSE):
			return errors.New("unable to bind GATEWAY_ADDR: address already in use")
		case errors.Is(err, syscall.EACCES):
			return errors.New("unable to bind GATEWAY_ADDR: permission denied")
		default:
			return errors.New("unable to bind; check GATEWAY_ADDR")
		}
	}
	return serve(ctx, newServer(ctx), listener, cfg.ShutdownTimeout)
}

func serve(ctx context.Context, server *http.Server, listener net.Listener, shutdownTimeout time.Duration) error {
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	slog.Info("gateway listening", "addr", listener.Addr())

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down gateway")
	// Give active handlers a fresh deadline rather than cancelling their requests.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return errors.Join(err, server.Close())
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
