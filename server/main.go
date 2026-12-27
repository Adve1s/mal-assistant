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

	"github.com/Adve1s/mal-assistant/server/internal/api"
	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/httpserver"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/recommend"
	"github.com/Adve1s/mal-assistant/server/internal/scoring"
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

// runUntilStopped starts job in its own goroutine. The returned function stops it and
// waits until it has returned.
func runUntilStopped(ctx context.Context, job func(context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		job(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

// assemble connects the parts of the app. The caller runs and closes them.
func assemble(ctx context.Context, log *slog.Logger, client *mal.Client, databasePath string) (*http.Server, *catalogue.Service, error) {
	model, err := scoring.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("load models: %w", err)
	}
	recommender := recommend.New(model)
	anime, err := catalogue.Open(ctx, log, client, databasePath, func(snapshot *catalogue.Snapshot) {
		start := time.Now()
		recommender.Use(snapshot)
		log.Info("recommendations prepared", "duration_ms", time.Since(start).Milliseconds())
	})
	if err != nil {
		return nil, nil, err
	}
	return httpserver.New(log, website.Files(), anime.Health, api.New(client, recommender).Register), anime, nil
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

	// Deferred calls run last to first: the jobs stop, then the MAL client they use, and
	// then the database closes.
	client := mal.New(log, cfg.malBaseURL, cfg.malClientID)
	server, anime, err := assemble(ctx, log, client, cfg.databasePath)
	if err != nil {
		return err
	}
	defer anime.Close()
	// Not from ctx, which ends while open requests may still need the client.
	defer runUntilStopped(context.Background(), client.Run)()

	listener, err := net.Listen("tcp", cfg.listenAddr)
	if err != nil {
		return err
	}
	log.Info("listening", "address", listener.Addr().String())

	defer runUntilStopped(ctx, anime.Run)()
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
