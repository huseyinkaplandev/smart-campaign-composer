package segment

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SMSEligibleSQL and EmailEligibleSQL are the consent filters over users
// aliased as u. They live only here, never in the rule DSL (CLAUDE.md
// invariant 5, DECISIONS #45); the D5 snapshot query must use them too.
const (
	SMSEligibleSQL   = "u.sms_opt_in AND u.phone IS NOT NULL"
	EmailEligibleSQL = "u.email_opt_in AND u.email IS NOT NULL"
)

const statementTimeoutSQL = "SET LOCAL statement_timeout = '5s'"

// Counts are the three audience numbers shown for a rule (DECISIONS #7).
type Counts struct {
	Matched       int64 `json:"matched"`
	SMSEligible   int64 `json:"sms_eligible"`
	EmailEligible int64 `json:"email_eligible"`
}

// Count runs the compiled rule against users and applies the consent filters.
func Count(ctx context.Context, pool *pgxpool.Pool, rule Rule) (Counts, error) {
	predicate, err := Compile(rule)
	if err != nil {
		return Counts{}, err
	}
	query := "SELECT count(*)," +
		" count(*) FILTER (WHERE " + SMSEligibleSQL + ")," +
		" count(*) FILTER (WHERE " + EmailEligibleSQL + ")" +
		" FROM users u WHERE " + predicate.SQL

	var counts Counts
	err = readOnly(ctx, pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, query, predicate.Args...).
			Scan(&counts.Matched, &counts.SMSEligible, &counts.EmailEligible)
	})
	if err != nil {
		return Counts{}, fmt.Errorf("count audience: %w", err)
	}
	return counts, nil
}

// readOnly runs fn in a read-only transaction with a statement timeout, so a
// compiled rule can neither write nor run unbounded.
func readOnly(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, statementTimeoutSQL); err != nil {
			return fmt.Errorf("set statement timeout: %w", err)
		}
		return fn(tx)
	})
}
