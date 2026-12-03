// Package delivery sends the messages of approved campaigns through a provider.
package delivery

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Channel is a way to reach a user.
type Channel string

const (
	ChannelSMS   Channel = "sms"
	ChannelEmail Channel = "email"
)

// Message is a claimed row of the queue.
type Message struct {
	ID        string
	ClaimID   string
	Channel   Channel
	Recipient string
	Subject   string
	Preheader string
	Body      string
	// Attempts is the number of earlier failed attempts.
	Attempts int
}

// Claim marks up to limit due messages of a channel as being sent and returns
// them. Only campaigns in sending are read, so nothing leaves before approval.
// The statement commits on its own: no row lock outlives it. A message belongs
// to its ClaimID until the lease ends.
func Claim(ctx context.Context, pool *pgxpool.Pool, channel Channel, limit int, lease time.Duration) ([]Message, error) {
	rows, err := pool.Query(ctx,
		`WITH due AS MATERIALIZED (
		     SELECT m.id FROM messages m JOIN campaigns c ON c.id = m.campaign_id
		     WHERE m.status = 'queued' AND m.channel = $1 AND m.next_attempt_at <= now() AND c.status = 'sending'
		     ORDER BY m.next_attempt_at, m.id
		     LIMIT $2
		     FOR UPDATE OF m SKIP LOCKED)
		 UPDATE messages m
		 SET status = 'sending', claim_id = gen_random_uuid(), locked_until = now() + make_interval(secs => $3)
		 FROM due WHERE m.id = due.id
		 RETURNING m.id::text, m.claim_id::text, m.channel, m.recipient, coalesce(m.rendered_subject, ''),
		           coalesce(m.rendered_preheader, ''), m.rendered_body, m.attempts`,
		channel, limit, lease.Seconds())
	if err != nil {
		return nil, fmt.Errorf("claim messages: %w", err)
	}
	claimed, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	if err != nil {
		return nil, fmt.Errorf("claim messages: %w", err)
	}
	return claimed, nil
}

// RecoverExpired returns messages whose lease ended to the queue. Their
// attempts stay: it is unknown whether the provider was called.
func RecoverExpired(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	tag, err := pool.Exec(ctx,
		`UPDATE messages SET status = 'queued', claim_id = NULL, locked_until = NULL
		 WHERE status = 'sending' AND locked_until < now()`)
	if err != nil {
		return 0, fmt.Errorf("recover messages: %w", err)
	}
	return tag.RowsAffected(), nil
}

// The functions below write the result of a claim. They change nothing and
// return false when the message belongs to another claim by now.

func markSent(ctx context.Context, pool *pgxpool.Pool, message Message, providerMessageID string) (bool, error) {
	return finishClaim(ctx, pool, message,
		`status = 'sent', attempts = attempts + 1, sent_at = now(), provider_message_id = $3, last_error = NULL`,
		providerMessageID)
}

func markFailed(ctx context.Context, pool *pgxpool.Pool, message Message, reason string) (bool, error) {
	return finishClaim(ctx, pool, message, `status = 'failed', attempts = attempts + 1, last_error = $3`, reason)
}

func scheduleRetry(ctx context.Context, pool *pgxpool.Pool, message Message, reason string, wait time.Duration) (bool, error) {
	return finishClaim(ctx, pool, message,
		`status = 'queued', attempts = attempts + 1, last_error = $3, next_attempt_at = now() + make_interval(secs => $4)`,
		reason, wait.Seconds())
}

// release returns a message that was not sent to the queue.
func release(ctx context.Context, pool *pgxpool.Pool, message Message) (bool, error) {
	return finishClaim(ctx, pool, message, `status = 'queued'`)
}

// finishClaim takes assignments only from the constants above.
func finishClaim(ctx context.Context, pool *pgxpool.Pool, message Message, assignments string, args ...any) (bool, error) {
	tag, err := pool.Exec(ctx,
		`UPDATE messages SET `+assignments+`, claim_id = NULL, locked_until = NULL
		 WHERE id = $1::uuid AND claim_id = $2::uuid AND status = 'sending'`,
		append([]any{message.ID, message.ClaimID}, args...)...)
	if err != nil {
		return false, fmt.Errorf("write message result: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
