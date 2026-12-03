package campaign

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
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
