// Package seed fills an empty database with deterministic fake users and events.
//
// The same seed constant and the same reference time always produce identical
// rows and ids. Event times are offsets from the reference time, and no event
// lands within one day of a 7/14/30/60/90 day boundary, so "last N days"
// audiences stay stable for at least a day after seeding.
package seed

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UserCount is the number of users a seed run inserts.
const UserCount = 5000

const (
	randomSeedHigh = 20261201
	randomSeedLow  = 5000
	eventWindow    = 88 * 24 * time.Hour
)

var windowBoundaries = []time.Duration{7, 14, 30, 60, 90}

// ErrNotEmpty is returned when the users table already has rows.
var ErrNotEmpty = errors.New("seed: users table is not empty")

// Stats reports how many rows a seed run inserted.
type Stats struct {
	Users  int64
	Events int64
}

type user struct {
	id         int64
	firstName  string
	lastName   string
	email      *string
	phone      *string
	city       string
	smsOptIn   bool
	emailOptIn bool
	createdAt  time.Time
}

type event struct {
	id         int64
	userID     int64
	eventType  string
	occurredAt time.Time
}

// Run seeds the database relative to now. It fails with ErrNotEmpty if users
// already exist, so it never mixes generated data with existing data.
func Run(ctx context.Context, pool *pgxpool.Pool, now time.Time) (Stats, error) {
	return run(ctx, pool, now, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return fmt.Errorf("lock users: %w", err)
		}
		var existing int64
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&existing); err != nil {
			return fmt.Errorf("count users: %w", err)
		}
		if existing > 0 {
			return ErrNotEmpty
		}
		return nil
	})
}

// Reset deletes every campaign, message, user and event and seeds again
// relative to now, in one transaction. Campaign ids are not restarted, so the
// address of a deleted campaign never opens a new one.
func Reset(ctx context.Context, pool *pgxpool.Pool, now time.Time) (Stats, error) {
	return run(ctx, pool, now, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			"TRUNCATE messages, campaign_contents, llm_calls, campaigns, user_events, users"); err != nil {
			return fmt.Errorf("delete all rows: %w", err)
		}
		return nil
	})
}

func run(ctx context.Context, pool *pgxpool.Pool, now time.Time, prepare func(pgx.Tx) error) (Stats, error) {
	users, events := generate(now)

	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := prepare(tx); err != nil {
			return err
		}

		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"users"},
			[]string{"id", "first_name", "last_name", "email", "phone", "city", "sms_opt_in", "email_opt_in", "created_at"},
			pgx.CopyFromSlice(len(users), func(index int) ([]any, error) {
				row := users[index]
				return []any{row.id, row.firstName, row.lastName, row.email, row.phone, row.city, row.smsOptIn, row.emailOptIn, row.createdAt}, nil
			}),
		); err != nil {
			return fmt.Errorf("copy users: %w", err)
		}

		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"user_events"},
			[]string{"id", "user_id", "type", "occurred_at"},
			pgx.CopyFromSlice(len(events), func(index int) ([]any, error) {
				row := events[index]
				return []any{row.id, row.userID, row.eventType, row.occurredAt}, nil
			}),
		); err != nil {
			return fmt.Errorf("copy user_events: %w", err)
		}

		for _, table := range []string{"users", "user_events"} {
			if _, err := tx.Exec(ctx,
				"SELECT setval(pg_get_serial_sequence($1, 'id'), (SELECT coalesce(max(id), 1) FROM "+table+"))",
				table,
			); err != nil {
				return fmt.Errorf("advance %s sequence: %w", table, err)
			}
		}
		return nil
	})
	if err != nil {
		return Stats{}, err
	}
	return Stats{Users: int64(len(users)), Events: int64(len(events))}, nil
}

func generate(now time.Time) ([]user, []event) {
	now = now.UTC().Truncate(time.Second)
	random := rand.New(rand.NewPCG(randomSeedHigh, randomSeedLow))

	users := make([]user, 0, UserCount)
	var events []event
	for index := range UserCount {
		id := int64(index + 1)
		current := newUser(random, id, now)
		users = append(users, current)
		for _, generated := range newEvents(random, id, now) {
			generated.id = int64(len(events) + 1)
			events = append(events, generated)
		}
	}
	return users, events
}

func newUser(random *rand.Rand, id int64, now time.Time) user {
	firstName := pick(random, firstNames)
	if random.IntN(200) == 0 {
		firstName = pick(random, longFirstNames)
	}
	lastName := pick(random, lastNames)

	current := user{
		id:         id,
		firstName:  firstName,
		lastName:   lastName,
		city:       pickCity(random),
		smsOptIn:   random.IntN(100) < 60,
		emailOptIn: random.IntN(100) < 70,
		createdAt:  now.Add(-time.Duration(91*24+random.IntN(630*24)) * time.Hour),
	}
	if random.IntN(100) < 90 {
		email := fmt.Sprintf("%s.%s.%d@example.com", asciiFold(firstName), asciiFold(lastName), id)
		current.email = &email
	}
	if random.IntN(100) < 85 {
		phone := fmt.Sprintf("+905%09d", random.IntN(1_000_000_000))
		current.phone = &phone
	}
	return current
}

// newEvents draws one behaviour profile per user. Offsets are measured back
// from now, so a larger offset is an earlier event.
func newEvents(random *rand.Rand, userID int64, now time.Time) []event {
	at := func(offset time.Duration, eventType string) event {
		return event{userID: userID, eventType: eventType, occurredAt: now.Add(-offset)}
	}

	switch profile := random.IntN(100); {
	case profile < 35:
		return nil
	case profile < 55:
		var abandoned []event
		for range 1 + random.IntN(3) {
			abandoned = append(abandoned, at(eventOffset(random, 0), "add_to_cart"))
		}
		return abandoned
	case profile < 75:
		cart := eventOffset(random, time.Hour)
		return []event{at(cart, "add_to_cart"), at(laterOffset(random, cart), "purchase")}
	case profile < 90:
		var purchases []event
		for range 1 + random.IntN(3) {
			purchases = append(purchases, at(eventOffset(random, 0), "purchase"))
		}
		return purchases
	default:
		purchase := eventOffset(random, time.Hour)
		return []event{at(purchase, "purchase"), at(laterOffset(random, purchase), "add_to_cart")}
	}
}

// eventOffset returns a whole-hour offset in (minimum, eventWindow] that is
// at least one day away from every window boundary.
func eventOffset(random *rand.Rand, minimum time.Duration) time.Duration {
	for {
		offset := time.Duration(1+random.IntN(int(eventWindow/time.Hour))) * time.Hour
		if offset > minimum && awayFromBoundaries(offset) {
			return offset
		}
	}
}

// laterOffset returns an allowed offset strictly smaller than earlier, i.e. an
// event that happened after it.
func laterOffset(random *rand.Rand, earlier time.Duration) time.Duration {
	for {
		offset := time.Duration(1+random.IntN(int(earlier/time.Hour))) * time.Hour
		if offset < earlier && awayFromBoundaries(offset) {
			return offset
		}
	}
}

func awayFromBoundaries(offset time.Duration) bool {
	for _, days := range windowBoundaries {
		distance := offset - days*24*time.Hour
		if distance < 0 {
			distance = -distance
		}
		if distance < 24*time.Hour {
			return false
		}
	}
	return true
}

func pick(random *rand.Rand, values []string) string {
	return values[random.IntN(len(values))]
}

func pickCity(random *rand.Rand) string {
	roll := random.IntN(100)
	for _, city := range cities {
		if roll < city.weight {
			return city.name
		}
		roll -= city.weight
	}
	return cities[len(cities)-1].name
}

var asciiReplacer = strings.NewReplacer(
	"ç", "c", "Ç", "c", "ğ", "g", "Ğ", "g", "ı", "i", "İ", "i",
	"ö", "o", "Ö", "o", "ş", "s", "Ş", "s", "ü", "u", "Ü", "u", " ", "",
)

func asciiFold(value string) string {
	return strings.ToLower(asciiReplacer.Replace(value))
}
