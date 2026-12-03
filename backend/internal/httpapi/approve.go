package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
)

// approveTimeout bounds how long an approval holds the campaign row.
const approveTimeout = 30 * time.Second

type campaignApproveResponse struct {
	CampaignID int64           `json:"campaign_id"`
	Status     campaign.Status `json:"status"`
}

type recipientOverflowResponse struct {
	Error         string `json:"error"`
	OverflowCount int64  `json:"overflow_count"`
}

// newCampaignApproveHandler serves POST /api/campaigns/{id}/approve. A failure
// leaves the campaign in content_ready. Stored content or a stored rule that no
// longer passes its validator has no code in the API contract and answers 500.
func newCampaignApproveHandler(pool *pgxpool.Pool, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), approveTimeout)
		defer cancel()
		id, ok := campaignID(request)
		if !ok {
			writeError(writer, http.StatusNotFound, "campaign_not_found")
			return
		}
		err := campaign.Approve(ctx, pool, id)
		var overflow *campaign.OverflowError
		switch {
		case err == nil:
			writeJSON(writer, http.StatusAccepted, campaignApproveResponse{CampaignID: id, Status: campaign.StatusSending})
		case errors.Is(err, campaign.ErrNotFound):
			writeError(writer, http.StatusNotFound, "campaign_not_found")
		case errors.Is(err, campaign.ErrConflict):
			writeError(writer, http.StatusConflict, "campaign_status_conflict")
		case errors.Is(err, campaign.ErrAudienceEmpty):
			writeError(writer, http.StatusUnprocessableEntity, "audience_empty")
		case errors.As(err, &overflow):
			writeJSON(writer, http.StatusUnprocessableEntity,
				recipientOverflowResponse{Error: "recipient_overflow", OverflowCount: overflow.Recipients})
		default:
			writeInternalError(writer, logger, "campaign approval failed", id, err)
		}
	})
}
