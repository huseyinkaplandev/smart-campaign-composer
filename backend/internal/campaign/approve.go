package campaign

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/segment"
)

// ErrAudienceEmpty means no user is eligible on either channel.
var ErrAudienceEmpty = errors.New("campaign: audience is empty")

// OverflowError means rendered messages exceed a channel limit (DECISIONS #11).
type OverflowError struct {
	// Recipients is the number of users with at least one such message.
	Recipients int64
}

func (e *OverflowError) Error() string {
	return fmt.Sprintf("campaign: %d recipients exceed a channel limit", e.Recipients)
}

// Approve writes one message per recipient and channel and moves the campaign
// from StatusContentReady to StatusSending, all in one transaction. The rule
// and the content are checked again and the audience is read again with the
// consent filters. It returns ErrNotFound, ErrConflict, ErrInvalidContent,
// ErrInvalidRule, ErrAudienceEmpty or *OverflowError and then changes nothing.
func Approve(ctx context.Context, pool *pgxpool.Pool, id int64) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		template, rule, err := lockForApproval(ctx, tx, id)
		if err != nil {
			return err
		}
		recipients, err := segment.Snapshot(ctx, tx, rule)
		if errors.Is(err, segment.ErrUnknownCity) {
			return ErrInvalidRule
		}
		if err != nil {
			return err
		}
		rows, overflowed := renderMessages(id, template, recipients)
		if len(rows) == 0 {
			return ErrAudienceEmpty
		}
		if overflowed > 0 {
			return &OverflowError{Recipients: overflowed}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"messages"}, messageColumns, pgx.CopyFromRows(rows)); err != nil {
			return fmt.Errorf("write messages: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET approved_at = now() WHERE id = $1`, id); err != nil {
			return fmt.Errorf("write approval: %w", err)
		}
		return Transition(ctx, tx, id, StatusContentReady, StatusSending)
	})
}

// lockForApproval locks the campaign, so a second approval waits here and then
// finds another status.
func lockForApproval(ctx context.Context, tx pgx.Tx, id int64) (content.Content, segment.Rule, error) {
	var status Status
	var brief string
	var rawRule []byte
	err := tx.QueryRow(ctx, `SELECT status, brief, segment_rule FROM campaigns WHERE id = $1 FOR UPDATE`, id).
		Scan(&status, &brief, &rawRule)
	if errors.Is(err, pgx.ErrNoRows) {
		return content.Content{}, segment.Rule{}, ErrNotFound
	}
	if err != nil {
		return content.Content{}, segment.Rule{}, fmt.Errorf("lock campaign: %w", err)
	}
	if status != StatusContentReady {
		return content.Content{}, segment.Rule{}, ErrConflict
	}
	var template content.Content
	err = tx.QueryRow(ctx,
		`SELECT sms_body, email_subject, email_preheader, email_body FROM campaign_contents WHERE campaign_id = $1`, id).
		Scan(&template.SMS.Body, &template.Email.Subject, &template.Email.Preheader, &template.Email.Body)
	if err != nil {
		return content.Content{}, segment.Rule{}, fmt.Errorf("read content: %w", err)
	}
	if problems := content.Validate(template, brief); len(problems) > 0 {
		return content.Content{}, segment.Rule{}, ErrInvalidContent
	}
	rule, ruleErrors := segment.Parse(rawRule)
	if len(ruleErrors) > 0 {
		return content.Content{}, segment.Rule{}, ErrInvalidRule
	}
	return template, rule, nil
}

var messageColumns = []string{
	"campaign_id", "channel", "user_id", "recipient", "rendered_subject", "rendered_preheader", "rendered_body",
}

// renderMessages returns the rows of all recipients and the number of
// recipients with a message over a channel limit.
func renderMessages(id int64, template content.Content, recipients []segment.Recipient) (rows [][]any, overflowed int64) {
	for _, recipient := range recipients {
		rendered := template.Render(content.Recipient{
			FirstName: recipient.FirstName, LastName: recipient.LastName, City: recipient.City,
		})
		tooLong := false
		if recipient.Phone != "" {
			tooLong = rendered.SMSTooLong()
			rows = append(rows, []any{id, "sms", recipient.UserID, recipient.Phone, nil, nil, rendered.SMS.Body})
		}
		if recipient.Email != "" {
			tooLong = tooLong || rendered.EmailTooLong()
			rows = append(rows, []any{id, "email", recipient.UserID, recipient.Email,
				rendered.Email.Subject, rendered.Email.Preheader, rendered.Email.Body})
		}
		if tooLong {
			overflowed++
		}
	}
	return rows, overflowed
}
