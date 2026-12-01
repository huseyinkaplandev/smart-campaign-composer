package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

const readinessTimeout = 2 * time.Second

// Check is one dependency the api needs before it can serve traffic.
type Check struct {
	Name string
	Run  func(ctx context.Context) error
}

type readinessResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func newReadinessHandler(checks []Check, timeout time.Duration, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), timeout)
		defer cancel()

		response := readinessResponse{Status: "ok", Checks: make(map[string]string, len(checks))}
		for _, check := range checks {
			if err := check.Run(ctx); err != nil {
				response.Status = "unavailable"
				response.Checks[check.Name] = "failed"
				if logger != nil {
					logger.Warn("readiness check failed", "check", check.Name, "error", err)
				}
				continue
			}
			response.Checks[check.Name] = "ok"
		}

		status := http.StatusOK
		if response.Status != "ok" {
			status = http.StatusServiceUnavailable
		}
		writeJSON(writer, status, response)
	})
}
