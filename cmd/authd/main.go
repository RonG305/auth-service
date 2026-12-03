package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/RonG305/auth-service/internal/platform/config"
	"github.com/RonG305/auth-service/internal/platform/database"
	"github.com/RonG305/auth-service/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		slog.Error("authd stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	// Load first: Load populates the environment from .env, and setupLogger
	// reads LOG_LEVEL out of it.
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	setupLogger()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.DB)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool, migrations.FS); err != nil {
		return err
	}

	router := newRouter(pool)

	server := newServer(cfg.HTTP, router)
	serverErr := startServer(server)

	return waitForShutdown(ctx, server, serverErr)
}

// Logger
func setupLogger() {
	level := slog.LevelInfo

	switch strings.ToLower(os.Getenv("LOG_LEVEL")) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}

	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(handler))
}

// Routes setup
func newRouter(pool *pgxpool.Pool) http.Handler {

	mux := http.NewServeMux()

	// Liveliness
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// readiness
	mux.HandleFunc("GET /readz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}

		stats := pool.Stat()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":          "ok",
			"db_total_conns":  stats.TotalConns(),
			"db_idle_conns":   stats.IdleConns(),
			"db_in_use":       stats.AcquiredConns(),
			"db_max_conns":    stats.MaxConns(),
			"db_waited_count": stats.EmptyAcquireCount(), // keeps rising = pool too small
		})

	})
	return mux

}

// server setup

func newServer(cfg config.HTTPConfig, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

// start server
func startServer(server *http.Server) <-chan error {
	errCh := make(chan error, 1)

	go func() {
		slog.Info("http: listening", "address", server.Addr)

		err := server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	return errCh
}

// shutdown
func waitForShutdown(ctx context.Context, server *http.Server, serverErr <-chan error) error {
	select {
	case err := <-serverErr:
		return fmt.Errorf("http server: %w", err)

	case <-ctx.Done():
		slog.Info("shutdown: signal received, finishing in-flight requests")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}

	slog.Info("shutdown: complete")
	return nil
}
