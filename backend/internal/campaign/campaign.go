// Package campaign owns the campaign rows and their state machine.
package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/segment"
)

// Status is a campaign's state.
type Status string

const (
	StatusDraft         Status = "draft"
	StatusAudienceReady Status = "audience_ready"
)

var (
	// ErrNotFound means there is no campaign with the id.
	ErrNotFound = errors.New("campaign: not found")
	// ErrConflict means the campaign's status does not allow the operation.
	ErrConflict = errors.New("campaign: status conflict")
	// ErrInvalidRule means a rule that segment.Parse rejects reached SaveSegment.
	ErrInvalidRule = errors.New("campaign: invalid rule")
)

// Campaign is the part of a campaign row that segment generation needs.
type Campaign struct {
	ID     int64
	Brief  string
	Status Status
}

// Segment is a validated rule with its audience counts.
type Segment struct {
	Rule                json.RawMessage
	UnsupportedCriteria []string
	Counts              segment.Counts
}

// Create inserts a draft campaign.
func Create(ctx context.Context, pool *pgxpool.Pool, brief string) (Campaign, error) {
	created := Campaign{Brief: brief}
	err := pool.QueryRow(ctx, `INSERT INTO campaigns (brief) VALUES ($1) RETURNING id, status`, brief).
		Scan(&created.ID, &created.Status)
	if err != nil {
		return Campaign{}, fmt.Errorf("create campaign: %w", err)
	}
	return created, nil
}

// Get returns the campaign or ErrNotFound.
func Get(ctx context.Context, pool *pgxpool.Pool, id int64) (Campaign, error) {
	found := Campaign{ID: id}
	err := pool.QueryRow(ctx, `SELECT brief, status FROM campaigns WHERE id = $1`, id).
		Scan(&found.Brief, &found.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Campaign{}, ErrNotFound
	}
	if err != nil {
		return Campaign{}, fmt.Errorf("get campaign: %w", err)
	}
	return found, nil
}

// SaveSegment writes the rule, the unsupported criteria and the counts and
// moves the campaign to StatusAudienceReady, all in one transaction. It
// returns ErrNotFound, ErrConflict or ErrInvalidRule and then changes nothing.
func SaveSegment(ctx context.Context, pool *pgxpool.Pool, id int64, generated Segment) error {
	criteria := generated.UnsupportedCriteria
	if criteria == nil {
		criteria = []string{}
	}
	encodedCriteria, err := json.Marshal(criteria)
	if err != nil {
		return fmt.Errorf("encode unsupported criteria: %w", err)
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var status Status
		err := tx.QueryRow(ctx, `SELECT status FROM campaigns WHERE id = $1 FOR UPDATE`, id).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock campaign: %w", err)
		}
		if !CanGenerateSegment(status) {
			return ErrConflict
		}
		if _, ruleErrors := segment.Parse(generated.Rule); len(ruleErrors) > 0 {
			return ErrInvalidRule
		}
		_, err = tx.Exec(ctx,
			`UPDATE campaigns SET segment_rule = $2::jsonb, unsupported_criteria = $3::jsonb,
			        matched_count = $4, sms_eligible_count = $5, email_eligible_count = $6
			 WHERE id = $1`,
			id, string(generated.Rule), string(encodedCriteria),
			generated.Counts.Matched, generated.Counts.SMSEligible, generated.Counts.EmailEligible)
		if err != nil {
			return fmt.Errorf("write segment: %w", err)
		}
		return Transition(ctx, tx, id, status, StatusAudienceReady)
	})
}
