// Package httpapi wires the HTTP routes of the api process.
package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm"
)

// Dependencies are the collaborators the routes need.
type Dependencies struct {
	ReadinessChecks []Check
	Pool            *pgxpool.Pool
	Segmenter       Segmenter
	Composer        Composer
	// LLMMode is reported to the UI and decides whether the mock scenario header
	// is read.
	LLMMode llm.Mode
	Logger  *slog.Logger
}

// NewRouter returns the api handler. It panics without a Pool, a Segmenter or
// a Composer, because the routes would otherwise fail only on the first request.
func NewRouter(dependencies Dependencies) http.Handler {
	if dependencies.Pool == nil {
		panic("httpapi: Dependencies.Pool is nil")
	}
	if dependencies.Segmenter == nil {
		panic("httpapi: Dependencies.Segmenter is nil")
	}
	if dependencies.Composer == nil {
		panic("httpapi: Dependencies.Composer is nil")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealth)
	mux.Handle("GET /readyz", newReadinessHandler(dependencies.ReadinessChecks, readinessTimeout, dependencies.Logger))
	mux.Handle("GET /api/mode", newModeHandler(dependencies.LLMMode))
	mux.Handle("POST /api/segments/count", newSegmentCountHandler(dependencies.Pool, dependencies.Logger))
	mux.Handle("POST /api/campaigns", newCampaignCreateHandler(dependencies.Pool, dependencies.Logger))
	mux.Handle("GET /api/campaigns/recent", newCampaignRecentHandler(dependencies.Pool, dependencies.Logger))
	mux.Handle("GET /api/campaigns/{id}", newCampaignGetHandler(dependencies.Pool, dependencies.Logger))
	mux.Handle("POST /api/campaigns/{id}/segment", newCampaignSegmentHandler(dependencies))
	mux.Handle("POST /api/campaigns/{id}/content", newCampaignContentHandler(dependencies))
	mux.Handle("POST /api/campaigns/{id}/approve", newCampaignApproveHandler(dependencies.Pool, dependencies.Logger))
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
