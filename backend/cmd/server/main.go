// Command server runs one of the backend processes: api, which also delivers
// the messages of approved campaigns, migrate or seed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/contentgen"
	"smart-campaign-composer/backend/internal/delivery"
	"smart-campaign-composer/backend/internal/httpapi"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/segmentgen"
	"smart-campaign-composer/backend/internal/store"
)

const usage = "usage: server <api|migrate [-seed]|seed [-reset]>"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, logger, os.Args[1:]); err != nil {
		logger.Error("exit", "error", err)
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is not set")
	}

	switch args[0] {
	case "api":
		return runAPI(ctx, logger, databaseURL)
	case "migrate":
		flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
		seedIfEmpty := flags.Bool("seed", false, "seed the database if the users table is empty")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		return runMigrate(ctx, logger, databaseURL, *seedIfEmpty)
	case "seed":
		flags := flag.NewFlagSet("seed", flag.ContinueOnError)
		reset := flags.Bool("reset", false, "delete every campaign, message, user and event first")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		return runSeed(ctx, logger, databaseURL, *reset)
	default:
		return fmt.Errorf("unknown command %q; %s", args[0], usage)
	}
}

func runMigrate(ctx context.Context, logger *slog.Logger, databaseURL string, seedIfEmpty bool) error {
	if err := store.Migrate(ctx, databaseURL); err != nil {
		return err
	}
	logger.Info("migrations applied")
	if !seedIfEmpty {
		return nil
	}
	err := runSeed(ctx, logger, databaseURL, false)
	if errors.Is(err, seed.ErrNotEmpty) {
		logger.Info("seed skipped, users table is not empty")
		return nil
	}
	return err
}

func runSeed(ctx context.Context, logger *slog.Logger, databaseURL string, reset bool) error {
	pool, err := store.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	seedDatabase := seed.Run
	if reset {
		seedDatabase = seed.Reset
	}
	stats, err := seedDatabase(ctx, pool, time.Now())
	if err != nil {
		return err
	}
	logger.Info("seed complete", "users", stats.Users, "events", stats.Events)
	return nil
}

func runAPI(ctx context.Context, logger *slog.Logger, databaseURL string) error {
	config, err := loadLLMConfig(os.Getenv)
	if err != nil {
		return err
	}
	provider, err := loadProvider(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := store.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	worker, err := delivery.NewWorker(pool, provider, delivery.DefaultConfig(), logger)
	if err != nil {
		return err
	}
	workerContext, stopWorker := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { worker.Run(workerContext) })
	// Runs before pool.Close, on every way out.
	defer func() {
		stopWorker()
		workers.Wait()
	}()

	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	server := &http.Server{
		Addr:              address,
		Handler:           newAPIHandler(pool, config, logger),
		ReadHeaderTimeout: 10 * time.Second,
	}

	serveErrors := make(chan error, 1)
	go func() {
		logger.Info("api listening", "address", address)
		serveErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serveErrors:
		return err
	case <-ctx.Done():
	}

	shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownContext); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	logger.Info("api stopped")
	return nil
}

// loadProvider reads the base URL of the SMS and email provider.
func loadProvider(getenv func(string) string) (*delivery.HTTPProvider, error) {
	base, err := url.Parse(getenv("PROVIDER_URL"))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, errors.New("PROVIDER_URL must be an http or https URL")
	}
	return delivery.NewHTTPProvider(base.String()), nil
}

func newAPIHandler(pool *pgxpool.Pool, config llmConfig, logger *slog.Logger) http.Handler {
	return newHandler(pool, config, newLLMClient(config, logger), logger)
}

func newHandler(pool *pgxpool.Pool, config llmConfig, client llm.Client, logger *slog.Logger) http.Handler {
	return httpapi.NewRouter(httpapi.Dependencies{
		ReadinessChecks: []httpapi.Check{{Name: "db", Run: pool.Ping}},
		Pool:            pool,
		Segmenter:       segmentgen.New(pool, client, config.segmentConfig(), logger),
		Composer:        contentgen.New(pool, client, config.contentConfig(), logger),
		LLMMode:         config.Mode,
		Logger:          logger,
	})
}
