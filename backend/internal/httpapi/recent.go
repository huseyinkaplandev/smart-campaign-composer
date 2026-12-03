package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
)

// briefStartLength is the most characters of a brief the list shows.
const briefStartLength = 80

type campaignSummaryResponse struct {
	ID         int64              `json:"id"`
	BriefStart string             `json:"brief_start"`
	Status     campaign.Status    `json:"status"`
	CreatedAt  time.Time          `json:"created_at"`
	Delivery   *campaign.Delivery `json:"delivery"`
}

type recentCampaignsResponse struct {
	Campaigns []campaignSummaryResponse `json:"campaigns"`
}

// newCampaignRecentHandler serves GET /api/campaigns/recent.
func newCampaignRecentHandler(pool *pgxpool.Pool, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		summaries, err := campaign.ListRecent(request.Context(), pool)
		if err != nil {
			writeInternalError(writer, logger, "campaign list failed", 0, err)
			return
		}
		response := recentCampaignsResponse{Campaigns: make([]campaignSummaryResponse, 0, len(summaries))}
		for _, summary := range summaries {
			response.Campaigns = append(response.Campaigns, campaignSummaryResponse{
				ID:         summary.ID,
				BriefStart: briefStart(summary.Brief),
				Status:     summary.Status,
				CreatedAt:  summary.CreatedAt,
				Delivery:   summary.Delivery,
			})
		}
		writeJSON(writer, http.StatusOK, response)
	})
}

// briefStart returns the brief on one line, cut to briefStartLength characters
// with an ellipsis.
func briefStart(brief string) string {
	characters := []rune(strings.Join(strings.Fields(brief), " "))
	if len(characters) <= briefStartLength {
		return string(characters)
	}
	return strings.TrimRight(string(characters[:briefStartLength]), " ") + "…"
}
