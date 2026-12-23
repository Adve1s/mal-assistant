// Command server runs the MAL Assistant API, background jobs and website.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/httpserver"
	"github.com/Adve1s/mal-assistant/server/internal/website"
)

// shutdownTimeout is under the 10 seconds Docker waits before killing the process.
const shutdownTimeout = 8 * time.Second

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := run(log); err != nil {
		log.Error("server failed", "error", err)
		os.Exit(1)
	}
}

// run serves until the process is told to stop, then lets open requests finish.
func run(log *slog.Logger) error {
	// Docker stops containers with SIGTERM; Ctrl+C sends SIGINT.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	listener, err := net.Listen("tcp", cfg.listenAddr)
	if err != nil {
		return err
	}
	log.Info("listening", "address", listener.Addr().String())

	server := httpserver.New(log, website.Files())
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	stop() // From here on, a second Ctrl+C kills the process at once.
	log.Info("shutting down")
	// ctx is already cancelled, so the deadline needs a fresh context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
