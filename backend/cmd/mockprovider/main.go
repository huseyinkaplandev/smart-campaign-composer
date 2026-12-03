// Command mockprovider runs the fake SMS and email provider.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"smart-campaign-composer/backend/internal/mockprovider"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("exit", "error", err)
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	config, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = ":8090"
	}
	server := &http.Server{
		Addr:              address,
		Handler:           mockprovider.New(config, logger).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	serveErrors := make(chan error, 1)
	go func() {
		logger.Info("mock provider listening", "address", address,
			"error_rate", config.ErrorRate, "latency", config.Latency.String())
		serveErrors <- server.ListenAndServe()
	}()
	select {
	case err := <-serveErrors:
		return err
	case <-ctx.Done():
	}
	shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownContext)
}

func loadConfig(getenv func(string) string) (mockprovider.Config, error) {
	config := mockprovider.Config{ErrorRate: 0.1, Latency: 50 * time.Millisecond}
	if value := getenv("MOCK_PROVIDER_ERROR_RATE"); value != "" {
		rate, err := strconv.ParseFloat(value, 64)
		if err != nil || !(rate >= 0 && rate <= 1) {
			return config, errors.New("MOCK_PROVIDER_ERROR_RATE must be a number from 0 to 1")
		}
		config.ErrorRate = rate
	}
	if value := getenv("MOCK_PROVIDER_LATENCY"); value != "" {
		latency, err := time.ParseDuration(value)
		if err != nil || latency < 0 {
			return config, errors.New("MOCK_PROVIDER_LATENCY must be a duration such as 50ms")
		}
		config.Latency = latency
	}
	return config, nil
}
