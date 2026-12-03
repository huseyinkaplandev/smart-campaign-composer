// Package campaign owns the campaign rows and their state machine.
package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/segment"
)

// Status is a campaign's state.
type Status string

const (
	StatusDraft         Status = "draft"
	StatusAudienceReady Status = "audience_ready"
	StatusContentReady  Status = "content_ready"
	StatusSending       Status = "sending"
	StatusCompleted     Status = "completed"
	StatusFailed        Status = "failed"
)

var (
	// ErrNotFound means there is no campaign with the id.
	ErrNotFound = errors.New("campaign: not found")
	// ErrConflict means the campaign's status does not allow the operation.
	ErrConflict = errors.New("campaign: status conflict")
	// ErrInvalidRule means a rule that segment.Parse rejects reached SaveSegment.
	ErrInvalidRule = errors.New("campaign: invalid rule")
	// ErrInvalidContent means content that content.Validate rejects reached SaveContent.
	ErrInvalidContent = errors.New("campaign: invalid content")
)

// Campaign is the part of a campaign row that generation needs.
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

// Detail is everything a reader of a campaign sees. The pointers and Rule are
// nil until a segment exists, Content is nil until content exists, Delivery is
// nil until the campaign is approved.
type Detail struct {
	Campaign
	Rule                json.RawMessage
	UnsupportedCriteria []string
	Matched             *int64
	SMSEligible         *int64
	EmailEligible       *int64
	Content             *content.Content
	Delivery            *Delivery
}

// Delivery holds the message counts of both channels.
type Delivery struct {
	SMS   ChannelCounts `json:"sms"`
	Email ChannelCounts `json:"email"`
}

// ChannelCounts are the messages of one channel. A message that is being sent
// or waits for a retry counts as queued, so Total = Queued + Sent + Failed.
type ChannelCounts struct {
	Total  int64 `json:"total"`
	Queued int64 `json:"queued"`
	Sent   int64 `json:"sent"`
	Failed int64 `json:"failed"`
}

// deliveryCounts is the FROM item d with the message counts of campaign c.
const deliveryCounts = `LATERAL (
    SELECT count(*) FILTER (WHERE channel = 'sms' AND m.status IN ('queued', 'sending')) AS sms_queued,
           count(*) FILTER (WHERE channel = 'sms' AND m.status = 'sent') AS sms_sent,
           count(*) FILTER (WHERE channel = 'sms' AND m.status = 'failed') AS sms_failed,
           count(*) FILTER (WHERE channel = 'email' AND m.status IN ('queued', 'sending')) AS email_queued,
           count(*) FILTER (WHERE channel = 'email' AND m.status = 'sent') AS email_sent,
           count(*) FILTER (WHERE channel = 'email' AND m.status = 'failed') AS email_failed
    FROM messages m WHERE m.campaign_id = c.id) d`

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

// GetDetail returns the campaign with its segment, content and message counts,
// read in one statement, or ErrNotFound.
func GetDetail(ctx context.Context, pool *pgxpool.Pool, id int64) (Detail, error) {
	found := Detail{Campaign: Campaign{ID: id}, UnsupportedCriteria: []string{}}
	var rule, criteria []byte
	var smsBody, subject, preheader, emailBody *string
	var delivery Delivery
	err := pool.QueryRow(ctx,
		`SELECT c.brief, c.status, c.segment_rule, c.unsupported_criteria,
		        c.matched_count, c.sms_eligible_count, c.email_eligible_count,
		        t.sms_body, t.email_subject, t.email_preheader, t.email_body,
		        d.sms_queued, d.sms_sent, d.sms_failed, d.email_queued, d.email_sent, d.email_failed
		 FROM campaigns c LEFT JOIN campaign_contents t ON t.campaign_id = c.id,
		 `+deliveryCounts+`
		 WHERE c.id = $1`, id).
		Scan(&found.Brief, &found.Status, &rule, &criteria,
			&found.Matched, &found.SMSEligible, &found.EmailEligible,
			&smsBody, &subject, &preheader, &emailBody,
			&delivery.SMS.Queued, &delivery.SMS.Sent, &delivery.SMS.Failed,
			&delivery.Email.Queued, &delivery.Email.Sent, &delivery.Email.Failed)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, fmt.Errorf("get campaign detail: %w", err)
	}
	found.Rule = rule
	if criteria != nil {
		if err := json.Unmarshal(criteria, &found.UnsupportedCriteria); err != nil {
			return Detail{}, fmt.Errorf("decode unsupported criteria: %w", err)
		}
	}
	if smsBody != nil {
		found.Content = &content.Content{
			SMS:   content.SMS{Body: *smsBody},
			Email: content.Email{Subject: *subject, Preheader: *preheader, Body: *emailBody},
		}
	}
	found.Delivery = approvedDelivery(found.Status, delivery)
	return found, nil
}

// RecentLimit is the most campaigns ListRecent returns.
const RecentLimit = 20

// Summary is one line of the campaign list. Delivery is nil until the campaign
// is approved.
type Summary struct {
	Campaign
	CreatedAt time.Time
	Delivery  *Delivery
}

// ListRecent returns the newest RecentLimit campaigns, newest first, with
// their message counts. The slice is empty, not nil, without campaigns.
func ListRecent(ctx context.Context, pool *pgxpool.Pool) ([]Summary, error) {
	rows, err := pool.Query(ctx,
		`SELECT c.id, c.brief, c.status, c.created_at,
		        d.sms_queued, d.sms_sent, d.sms_failed, d.email_queued, d.email_sent, d.email_failed
		 FROM (SELECT id, brief, status, created_at FROM campaigns
		       ORDER BY created_at DESC, id DESC LIMIT $1) c,
		 `+deliveryCounts+`
		 ORDER BY c.created_at DESC, c.id DESC`, RecentLimit)
	if err != nil {
		return nil, fmt.Errorf("list recent campaigns: %w", err)
	}
	summaries, err := pgx.AppendRows([]Summary{}, rows, func(row pgx.CollectableRow) (Summary, error) {
		var found Summary
		var counts Delivery
		err := row.Scan(&found.ID, &found.Brief, &found.Status, &found.CreatedAt,
			&counts.SMS.Queued, &counts.SMS.Sent, &counts.SMS.Failed,
			&counts.Email.Queued, &counts.Email.Sent, &counts.Email.Failed)
		found.Delivery = approvedDelivery(found.Status, counts)
		return found, err
	})
	if err != nil {
		return nil, fmt.Errorf("list recent campaigns: %w", err)
	}
	return summaries, nil
}

// approvedDelivery adds the totals, or returns nil before the approval.
func approvedDelivery(status Status, counts Delivery) *Delivery {
	switch status {
	case StatusSending, StatusCompleted, StatusFailed:
		counts.SMS.Total = counts.SMS.Queued + counts.SMS.Sent + counts.SMS.Failed
		counts.Email.Total = counts.Email.Queued + counts.Email.Sent + counts.Email.Failed
		return &counts
	}
	return nil
}

// SaveSegment writes the rule, the unsupported criteria and the counts,
// deletes the content and moves the campaign to StatusAudienceReady, all in
// one transaction. It returns ErrNotFound, ErrConflict or ErrInvalidRule and then changes nothing.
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
		if _, err := tx.Exec(ctx, `DELETE FROM campaign_contents WHERE campaign_id = $1`, id); err != nil {
			return fmt.Errorf("delete content: %w", err)
		}
		return Transition(ctx, tx, id, status, StatusAudienceReady)
	})
}

// SaveContent writes the content, replacing any earlier one, and moves the
// campaign to StatusContentReady, all in one transaction. The content is
// validated against the stored brief once more. It returns ErrNotFound,
// ErrConflict or ErrInvalidContent and then changes nothing.
func SaveContent(ctx context.Context, pool *pgxpool.Pool, id int64, generated content.Content) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var status Status
		var brief string
		err := tx.QueryRow(ctx, `SELECT status, brief FROM campaigns WHERE id = $1 FOR UPDATE`, id).
			Scan(&status, &brief)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock campaign: %w", err)
		}
		if !CanGenerateContent(status) {
			return ErrConflict
		}
		if problems := content.Validate(generated, brief); len(problems) > 0 {
			return ErrInvalidContent
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO campaign_contents (campaign_id, sms_body, email_subject, email_preheader, email_body)
			 VALUES ($1, $2, $3, $4, $5)
			 ON CONFLICT (campaign_id) DO UPDATE SET sms_body = EXCLUDED.sms_body,
			     email_subject = EXCLUDED.email_subject, email_preheader = EXCLUDED.email_preheader,
			     email_body = EXCLUDED.email_body, updated_at = now()`,
			id, generated.SMS.Body, generated.Email.Subject, generated.Email.Preheader, generated.Email.Body)
		if err != nil {
			return fmt.Errorf("write content: %w", err)
		}
		return Transition(ctx, tx, id, status, StatusContentReady)
	})
}
