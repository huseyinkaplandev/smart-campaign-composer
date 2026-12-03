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
	// A brief over maxBriefRunes must still be read to be answered with
	// brief_too_long, escaped or not.
	maxCampaignBodyBytes = 64 * 1024
	maxBriefRunes        = 2000
	generationTimeout    = 60 * time.Second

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
			writeInternalError(writer, logger, "campaign create failed", 0, err)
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

// withMockScenario reads the scenario header, in mock mode only. It returns
// false for an unknown scenario.
func withMockScenario(ctx context.Context, request *http.Request, mode llm.Mode) (context.Context, bool) {
	name := request.Header.Get(mockScenarioHeader)
	if name == "" || mode != llm.ModeMock {
		return ctx, true
	}
	scenario, err := mock.ParseScenario(name)
	if err != nil {
		return ctx, false
	}
	return mock.WithScenario(ctx, scenario), true
}

func campaignID(request *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(request.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// newCampaignSegmentHandler serves POST /api/campaigns/{id}/segment. A failure
// leaves the campaign's status and previous segment unchanged.
func newCampaignSegmentHandler(dependencies Dependencies) http.Handler {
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
			invalidSegmentResponse{Error: "segment_invalid", Errors: nonNil(invalid.Errors)})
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

// writeFailure answers 504 or 500, for the generation endpoints.
func writeFailure(writer http.ResponseWriter, logger *slog.Logger, message string, id int64, err error) {
	if isTimeout(err) {
		writeLogged(writer, logger, http.StatusGatewayTimeout, "timeout", message, id, err)
		return
	}
	writeInternalError(writer, logger, message, id, err)
}

// writeInternalError answers 500, timeouts included: the API contract has 504
// only on the generation endpoints.
func writeInternalError(writer http.ResponseWriter, logger *slog.Logger, message string, id int64, err error) {
	writeLogged(writer, logger, http.StatusInternalServerError, "internal_error", message, id, err)
}

// writeLogged puts the error text in the log only. It never holds the brief or
// the model's answer, because the generators drop the client's text and the
// database binds both as parameters. id 0 means there is no campaign yet.
func writeLogged(writer http.ResponseWriter, logger *slog.Logger, status int, code, message string, id int64, err error) {
	if logger != nil {
		attributes := []any{"code", code, "error", err}
		if id != 0 {
			attributes = append(attributes, "campaign_id", id)
		}
		logger.Error(message, attributes...)
	}
	writeError(writer, status, code)
}

// nonNil makes a nil slice encode as [] instead of null.
func nonNil[Item any](items []Item) []Item {
	if items == nil {
		return []Item{}
	}
	return items
}
