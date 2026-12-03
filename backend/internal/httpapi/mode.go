package httpapi

import (
	"net/http"

	"smart-campaign-composer/backend/internal/llm"
)

type modeResponse struct {
	LLMMode llm.Mode `json:"llm_mode"`
}

// newModeHandler serves GET /api/mode.
func newModeHandler(mode llm.Mode) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusOK, modeResponse{LLMMode: mode})
	})
}
