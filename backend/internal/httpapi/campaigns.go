package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/segmentgen"
)

const (
	maxCampaignBodyBytes = 8 * 1024
	maxBriefRunes        = 2000
	segmentTimeout       = 60 * time.Second

	mockScenarioHeader = "X-LLM-Mock-Scenario"
)

// Segmenter proposes a validated segment rule for a brief.
type Segmenter interface {
	Generate(ctx context.Context, campaignID int64, brief string) (segmentgen.Result, error)
}

type campaignResponse struct {
	ID     int64           `json:"id"`
	Status campaign.Status `json:"status"`
}

type campaignSegmentResponse struct {
	CampaignID          int64           `json:"campaign_id"`
	Status              campaign.Status `json:"status"`
	Rule                json.RawMessage `json:"rule"`
	UnsupportedCriteria []string        `json:"unsupported_criteria"`
	segment.Counts
}

type errorResponse struct {
	Error string `json:"error"`
}

type invalidSegmentResponse struct {
	Error  string          `json:"error"`
	Errors []segment.Error `json:"errors"`
}

type needsCriteriaErrorResponse struct {
	Error               string   `json:"error"`
	Reason              string   `json:"reason"`
	UnsupportedCriteria []string `json:"unsupported_criteria"`
}

func writeError(writer http.ResponseWriter, status int, code string) {
	writeJSON(writer, status, errorResponse{Error: code})
}

// newCampaignCreateHandler serves POST /api/campaigns. The brief is stored
// verbatim.
func newCampaignCreateHandler(pool *pgxpool.Pool, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, maxCampaignBodyBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(writer, http.StatusRequestEntityTooLarge, "body_too_large")
				return
			}
			writeError(writer, http.StatusBadRequest, "invalid_body")
			return
		}
		brief, ok := decodeBrief(body)
		if !ok {
			writeError(writer, http.StatusBadRequest, "invalid_body")
			return
		}
		if code := briefProblem(brief); code != "" {
			writeError(writer, http.StatusUnprocessableEntity, code)
			return
		}

		created, err := campaign.Create(request.Context(), pool, brief)
		if err != nil {
			writeFailure(writer, logger, "campaign create failed", 0, err)
			return
		}
		writeJSON(writer, http.StatusCreated, campaignResponse{ID: created.ID, Status: created.Status})
	})
}

func decodeBrief(body []byte) (string, bool) {
	// encoding/json replaces invalid UTF-8 silently.
	if !utf8.Valid(body) {
		return "", false
	}
	var fields struct {
		Brief string `json:"brief"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fields); err != nil {
		return "", false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return "", false
	}
	return fields.Brief, true
}

func briefProblem(brief string) string {
	if strings.TrimSpace(brief) == "" {
		return "brief_empty"
	}
	if utf8.RuneCountInString(brief) > maxBriefRunes {
		return "brief_too_long"
	}
	for _, character := range brief {
		switch character {
		case '\n', '\r', '\t':
			continue
		}
		// encoding/json turns lone surrogate escapes into U+FFFD.
		if character == utf8.RuneError || unicode.IsControl(character) {
			return "brief_invalid"
		}
	}
	return ""
}

// newCampaignSegmentHandler serves POST /api/campaigns/{id}/segment. A failure
// leaves the campaign's status and previous segment unchanged.
func newCampaignSegmentHandler(dependencies Dependencies) http.Handler {
	pool, logger := dependencies.Pool, dependencies.Logger
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), segmentTimeout)
		defer cancel()

		if name := request.Header.Get(mockScenarioHeader); name != "" && dependencies.LLMMode == llm.ModeMock {
			scenario, err := mock.ParseScenario(name)
			if err != nil {
				writeError(writer, http.StatusBadRequest, "unknown_mock_scenario")
				return
			}
			ctx = mock.WithScenario(ctx, scenario)
		}

		id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			writeError(writer, http.StatusNotFound, "campaign_not_found")
			return
		}
		found, err := campaign.Get(ctx, pool, id)
		if err != nil {
			writeSegmentError(writer, logger, id, err)
			return
		}
		if !campaign.CanGenerateSegment(found.Status) {
			writeError(writer, http.StatusConflict, "campaign_status_conflict")
			return
		}

		generated, err := dependencies.Segmenter.Generate(ctx, id, found.Brief)
		if err != nil {
			writeSegmentError(writer, logger, id, err)
			return
		}
		counts, err := segment.Count(ctx, pool, generated.Rule)
		if err != nil {
			writeSegmentError(writer, logger, id, err)
			return
		}
		err = campaign.SaveSegment(ctx, pool, id, campaign.Segment{
			Rule:                generated.RawRule,
			UnsupportedCriteria: generated.UnsupportedCriteria,
			Counts:              counts,
		})
		if err != nil {
			writeSegmentError(writer, logger, id, err)
			return
		}
		writeJSON(writer, http.StatusOK, campaignSegmentResponse{
			CampaignID:          id,
			Status:              campaign.StatusAudienceReady,
			Rule:                generated.RawRule,
			UnsupportedCriteria: nonNil(generated.UnsupportedCriteria),
			Counts:              counts,
		})
	})
}

func writeSegmentError(writer http.ResponseWriter, logger *slog.Logger, id int64, err error) {
	var invalid *segmentgen.ErrInvalid
	var needsCriteria *segmentgen.ErrNeedsCriteria
	switch {
	case errors.Is(err, campaign.ErrNotFound):
		writeError(writer, http.StatusNotFound, "campaign_not_found")
	case errors.Is(err, campaign.ErrConflict):
		writeError(writer, http.StatusConflict, "campaign_status_conflict")
	case errors.As(err, &invalid):
		writeJSON(writer, http.StatusUnprocessableEntity,
			invalidSegmentResponse{Error: "segment_invalid", Errors: invalid.Errors})
	case errors.As(err, &needsCriteria):
		writeJSON(writer, http.StatusUnprocessableEntity, needsCriteriaErrorResponse{
			Error:               "brief_needs_criteria",
			Reason:              needsCriteria.Reason,
			UnsupportedCriteria: nonNil(needsCriteria.UnsupportedCriteria),
		})
	case errors.Is(err, segmentgen.ErrRefusal):
		writeError(writer, http.StatusBadGateway, "llm_refusal")
	case errors.Is(err, segmentgen.ErrMaxTokens):
		writeError(writer, http.StatusBadGateway, "llm_max_tokens")
	case errors.Is(err, llm.ErrUnavailable):
		writeError(writer, http.StatusBadGateway, "llm_unavailable")
	case errors.Is(err, llm.ErrTimeout):
		writeError(writer, http.StatusGatewayTimeout, "timeout")
	default:
		writeFailure(writer, logger, "segment generation failed", id, err)
	}
}

// writeFailure answers 504 or 500. The error text goes to the log only; it
// never holds the brief or the model's answer, because segmentgen drops the
// client's text and the database binds both as parameters. id 0 means there is
// no campaign yet.
func writeFailure(writer http.ResponseWriter, logger *slog.Logger, message string, id int64, err error) {
	status, code := http.StatusInternalServerError, "internal_error"
	if isTimeout(err) {
		status, code = http.StatusGatewayTimeout, "timeout"
	}
	if logger != nil {
		attributes := []any{"code", code, "error", err}
		if id != 0 {
			attributes = append(attributes, "campaign_id", id)
		}
		logger.Error(message, attributes...)
	}
	writeError(writer, status, code)
}

func nonNil(criteria []string) []string {
	if criteria == nil {
		return []string{}
	}
	return criteria
}
