package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/contentgen"
	"smart-campaign-composer/backend/internal/llm"
)

// Composer proposes validated content for a brief.
type Composer interface {
	Generate(ctx context.Context, campaignID int64, brief string) (content.Content, error)
}

type campaignContentResponse struct {
	CampaignID int64           `json:"campaign_id"`
	Status     campaign.Status `json:"status"`
	content.Content
}

type invalidContentResponse struct {
	Error  string          `json:"error"`
	Errors []content.Error `json:"errors"`
}

type campaignDetailResponse struct {
	ID                  int64            `json:"id"`
	Brief               string           `json:"brief"`
	Status              campaign.Status  `json:"status"`
	Rule                json.RawMessage  `json:"rule"`
	UnsupportedCriteria []string         `json:"unsupported_criteria"`
	Matched             *int64           `json:"matched"`
	SMSEligible         *int64           `json:"sms_eligible"`
	EmailEligible       *int64           `json:"email_eligible"`
	Content             *content.Content `json:"content"`
	// Delivery is null before approval.
	Delivery *campaign.Delivery `json:"delivery"`
}

// newCampaignGetHandler serves GET /api/campaigns/{id}.
func newCampaignGetHandler(pool *pgxpool.Pool, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		id, ok := campaignID(request)
		if !ok {
			writeError(writer, http.StatusNotFound, "campaign_not_found")
			return
		}
		found, err := campaign.GetDetail(request.Context(), pool, id)
		if errors.Is(err, campaign.ErrNotFound) {
			writeError(writer, http.StatusNotFound, "campaign_not_found")
			return
		}
		if err != nil {
			writeInternalError(writer, logger, "campaign read failed", id, err)
			return
		}
		writeJSON(writer, http.StatusOK, campaignDetailResponse{
			ID:                  found.ID,
			Brief:               found.Brief,
			Status:              found.Status,
			Rule:                found.Rule,
			UnsupportedCriteria: nonNil(found.UnsupportedCriteria),
			Matched:             found.Matched,
			SMSEligible:         found.SMSEligible,
			EmailEligible:       found.EmailEligible,
			Content:             found.Content,
			Delivery:            found.Delivery,
		})
	})
}

// newCampaignContentHandler serves POST /api/campaigns/{id}/content. A failure
// leaves the campaign's status and previous content unchanged.
func newCampaignContentHandler(dependencies Dependencies) http.Handler {
	pool, logger := dependencies.Pool, dependencies.Logger
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), generationTimeout)
		defer cancel()

		ctx, ok := withMockScenario(ctx, request, dependencies.LLMMode)
		if !ok {
			writeError(writer, http.StatusBadRequest, "unknown_mock_scenario")
			return
		}
		id, ok := campaignID(request)
		if !ok {
			writeError(writer, http.StatusNotFound, "campaign_not_found")
			return
		}
		found, err := campaign.Get(ctx, pool, id)
		if err != nil {
			writeContentError(writer, logger, id, err)
			return
		}
		if !campaign.CanGenerateContent(found.Status) {
			writeError(writer, http.StatusConflict, "campaign_status_conflict")
			return
		}

		generated, err := dependencies.Composer.Generate(ctx, id, found.Brief)
		if err != nil {
			writeContentError(writer, logger, id, err)
			return
		}
		if err := campaign.SaveContent(ctx, pool, id, generated); err != nil {
			writeContentError(writer, logger, id, err)
			return
		}
		writeJSON(writer, http.StatusOK, campaignContentResponse{
			CampaignID: id, Status: campaign.StatusContentReady, Content: generated,
		})
	})
}

func writeContentError(writer http.ResponseWriter, logger *slog.Logger, id int64, err error) {
	var invalid *contentgen.ErrInvalid
	switch {
	case errors.Is(err, campaign.ErrNotFound):
		writeError(writer, http.StatusNotFound, "campaign_not_found")
	case errors.Is(err, campaign.ErrConflict):
		writeError(writer, http.StatusConflict, "campaign_status_conflict")
	case errors.As(err, &invalid):
		writeJSON(writer, http.StatusUnprocessableEntity,
			invalidContentResponse{Error: "content_invalid", Errors: nonNil(invalid.Errors)})
	case errors.Is(err, contentgen.ErrRefusal):
		writeError(writer, http.StatusBadGateway, "llm_refusal")
	case errors.Is(err, contentgen.ErrMaxTokens):
		writeError(writer, http.StatusBadGateway, "llm_max_tokens")
	case errors.Is(err, llm.ErrUnavailable):
		writeError(writer, http.StatusBadGateway, "llm_unavailable")
	case errors.Is(err, llm.ErrTimeout):
		writeError(writer, http.StatusGatewayTimeout, "timeout")
	default:
		writeFailure(writer, logger, "content generation failed", id, err)
	}
}
