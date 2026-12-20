// Command api runs the What's in a Bottle backend.
//
//	api server    serve the API (default)
//	api migrate   create or update the database schema, then exit
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/Infinite-Locus-Product/wiab-be/internal/adapter/postgres"
	"github.com/Infinite-Locus-Product/wiab-be/internal/bootstrap"
	"github.com/Infinite-Locus-Product/wiab-be/internal/platform/config"
	"github.com/Infinite-Locus-Product/wiab-be/internal/platform/database"
	"github.com/Infinite-Locus-Product/wiab-be/internal/platform/logx"
)

func main() {
	_ = godotenv.Load() // optional local .env; real environments inject variables directly
	cmd := "server"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if err := run(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(cmd string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	logx.Setup(cfg.Env, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "server":
		return serve(ctx, cfg)
	case "migrate":
		return migrate(ctx, cfg)
	default:
		return fmt.Errorf("unknown command %q (use server or migrate)", cmd)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	application, err := bootstrap.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()

	router, err := application.Router()
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr: ":" + cfg.HTTPPort, Handler: router,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second,
	}
	failed := make(chan error, 1)
	go func() {
		slog.Info("wiab api listening", "addr", srv.Addr, "env", cfg.Env, "base_path", cfg.BasePath)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func migrate(ctx context.Context, cfg config.Config) error {
	db, err := database.Open(ctx, cfg.DB, 60*time.Second)
	if err != nil {
		return err
	}
	if err := postgres.Migrate(db); err != nil {
		return err
	}
	slog.Info("schema is up to date")
	return nil
}
