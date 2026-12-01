// Package httpapi wires the HTTP routes of the api process.
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// Dependencies are the collaborators the routes need.
type Dependencies struct {
	ReadinessChecks []Check
	Logger          *slog.Logger
}

// NewRouter returns the api handler.
func NewRouter(dependencies Dependencies) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealth)
	mux.Handle("GET /readyz", newReadinessHandler(dependencies.ReadinessChecks, readinessTimeout, dependencies.Logger))
	return mux
}

func handleHealth(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(writer http.ResponseWriter, status int, body any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(body)
}
