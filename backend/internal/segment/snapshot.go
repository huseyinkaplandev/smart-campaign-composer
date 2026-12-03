package segment

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ErrUnknownCity means a rule names a city that no user lives in.
var ErrUnknownCity = errors.New("segment: rule names an unknown city")

// Recipient is a user of the audience. Phone is empty when the user may not
// get an SMS, Email is empty when the user may not get an email.
type Recipient struct {
	UserID    int64
	FirstName string
	LastName  string
	City      string
	Phone     string
	Email     string
}

// Snapshot lists the users of the audience that may be reached on at least one
// channel, read inside tx. The consent filters are part of the query (CLAUDE.md
// invariant 5). A rule that names a city no user lives in is rejected.
func Snapshot(ctx context.Context, tx pgx.Tx, rule Rule) ([]Recipient, error) {
	predicate, err := Compile(rule)
	if err != nil {
		return nil, err
	}
	query := "SELECT u.id, u.first_name, u.last_name, u.city," +
		" CASE WHEN " + SMSEligibleSQL + " THEN u.phone ELSE '' END," +
		" CASE WHEN " + EmailEligibleSQL + " THEN u.email ELSE '' END" +
		" FROM users u WHERE ((" + SMSEligibleSQL + ") OR (" + EmailEligibleSQL + ")) AND (" + predicate.SQL + ")" +
		" ORDER BY u.id"

	if _, err := tx.Exec(ctx, statementTimeoutSQL); err != nil {
		return nil, fmt.Errorf("set statement timeout: %w", err)
	}
	rows, err := tx.Query(ctx, query, predicate.Args...)
	if err != nil {
		return nil, fmt.Errorf("snapshot audience: %w", err)
	}
	recipients, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Recipient])
	if err != nil {
		return nil, fmt.Errorf("snapshot audience: %w", err)
	}
	if len(recipients) > 0 {
		cities, err := queryCities(ctx, tx)
		if err != nil {
			return nil, err
		}
		if len(rule.UnknownCities(cities)) > 0 {
			return nil, ErrUnknownCity
		}
	}
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout TO DEFAULT"); err != nil {
		return nil, fmt.Errorf("reset statement timeout: %w", err)
	}
	return recipients, nil
}
