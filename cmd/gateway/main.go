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
		if ctx.Err() != nil {
			return nil
		}
		return listenError(err)
	}
	return serve(ctx, newServer(ctx), listener, cfg.ShutdownTimeout)
}

func listenError(err error) error {
	// Listener errors can include the raw address, even if it is a misplaced secret.
	var addrErr *net.AddrError
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return errors.New("unable to bind GATEWAY_ADDR: address already in use")
	case errors.Is(err, syscall.EADDRNOTAVAIL):
		return errors.New("unable to bind GATEWAY_ADDR: address not available on this host")
	case errors.Is(err, syscall.EACCES):
		return errors.New("unable to bind GATEWAY_ADDR: permission denied")
	case errors.Is(err, syscall.EMFILE):
		return errors.New("unable to bind gateway listener: process file descriptor limit reached")
	case errors.Is(err, syscall.ENFILE):
		return errors.New("unable to bind gateway listener: system-wide file descriptor limit reached")
	case errors.As(err, &addrErr):
		return errors.New("unable to bind GATEWAY_ADDR: invalid address")
	case errors.As(err, &dnsErr):
		return errors.New("unable to resolve GATEWAY_ADDR")
	default:
		return errors.New("unable to bind gateway listener")
	}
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
