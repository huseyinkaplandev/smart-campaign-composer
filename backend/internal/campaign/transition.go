package campaign

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CanGenerateSegment reports whether a segment may be generated in status.
func CanGenerateSegment(status Status) bool {
	switch status {
	case StatusDraft, StatusAudienceReady, StatusContentReady:
		return true
	default:
		return false
	}
}

// CanGenerateContent reports whether content may be generated in status.
func CanGenerateContent(status Status) bool {
	switch status {
	case StatusAudienceReady, StatusContentReady:
		return true
	default:
		return false
	}
}

// Transition is the only way a campaign's status changes (CLAUDE.md
// invariant 3). It returns ErrConflict when the status is not from.
func Transition(ctx context.Context, tx pgx.Tx, id int64, from, to Status) error {
	tag, err := tx.Exec(ctx,
		`UPDATE campaigns SET status = $3, updated_at = now() WHERE id = $1 AND status = $2`, id, from, to)
	if err != nil {
		return fmt.Errorf("transition campaign: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// FinishDelivered ends every sending campaign that has no message left to send:
// completed when at least one message was sent, failed when none was. It is
// the set form of Transition; one statement decides and writes, so it is safe
// to run at any time and as often as wanted.
func FinishDelivered(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	tag, err := pool.Exec(ctx,
		`UPDATE campaigns c
		 SET status = CASE WHEN EXISTS (SELECT 1 FROM messages m WHERE m.campaign_id = c.id AND m.status = 'sent')
		                   THEN $2 ELSE $3 END,
		     updated_at = now()
		 WHERE c.status = $1
		   AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.campaign_id = c.id AND m.status IN ('queued', 'sending'))`,
		StatusSending, StatusCompleted, StatusFailed)
	if err != nil {
		return 0, fmt.Errorf("finish campaigns: %w", err)
	}
	return tag.RowsAffected(), nil
}
