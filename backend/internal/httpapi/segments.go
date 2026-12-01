package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/segment"
)

type segmentErrorsResponse struct {
	Errors []segment.Error `json:"errors"`
}

// newSegmentCountHandler serves POST /api/segments/count. The body is a rule;
// the response is the three audience counts or the full list of rule errors.
func newSegmentCountHandler(pool *pgxpool.Pool, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, segment.MaxBodyBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeJSON(writer, http.StatusRequestEntityTooLarge, segmentErrorsResponse{Errors: []segment.Error{{
					Path: "$", Code: segment.CodeTooLarge, Message: "rule is larger than the limit",
				}}})
				return
			}
			writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "could not read request body"})
			return
		}

		rule, ruleErrors := segment.Parse(body)
		if len(ruleErrors) > 0 {
			writeJSON(writer, http.StatusUnprocessableEntity, segmentErrorsResponse{Errors: ruleErrors})
			return
		}

		counts, err := segment.Count(request.Context(), pool, rule)
		if err != nil {
			if isTimeout(err) {
				if logger != nil {
					logger.Warn("segment count timed out", "error", err)
				}
				writeJSON(writer, http.StatusGatewayTimeout, map[string]string{"error": "segment count timed out"})
				return
			}
			if logger != nil {
				logger.Error("segment count failed", "error", err)
			}
			writeJSON(writer, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
		writeJSON(writer, http.StatusOK, counts)
	})
}

// queryCanceled is the SQLSTATE Postgres returns when statement_timeout stops
// a statement.
const queryCanceled = "57014"

// isTimeout reports a count that ran out of time: the request was canceled or
// passed its deadline, or Postgres canceled the statement.
func isTimeout(err error) bool {
	var pgError *pgconn.PgError
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded) ||
		pgconn.Timeout(err) ||
		(errors.As(err, &pgError) && pgError.Code == queryCanceled)
}
