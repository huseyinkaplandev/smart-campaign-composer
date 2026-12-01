package segment

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/seed/seedtest"
	"smart-campaign-composer/backend/internal/store/storetest"
)

type eligibility struct{ sms, email bool }

// referenceCases pair a rule with the hand-written query it must reproduce.
var referenceCases = []struct {
	name         string
	rule         string
	referenceSQL string
}{
	{"sample brief", sampleBriefRule, seedtest.SampleBriefAudienceSQL},
	{
		"recent buyers in Ankara or İzmir",
		`{"all": [{"attribute": "city", "op": "in", "values": ["Ankara", "İzmir"]}, {"event": "purchase", "op": "occurred", "within_days": 14}]}`,
		seedtest.RecentBuyersInAnkaraOrIzmirSQL,
	},
	{
		"Bursa or recent cart outside İstanbul",
		`{"any": [{"attribute": "city", "op": "eq", "value": "Bursa"}, {"all": [{"attribute": "city", "op": "neq", "value": "İstanbul"}, {"event": "add_to_cart", "op": "occurred", "within_days": 7}]}]}`,
		seedtest.BursaOrRecentCartOutsideIstanbulSQL,
	},
	{
		"lapsed outside big cities",
		`{"all": [{"attribute": "city", "op": "not_in", "values": ["İstanbul", "Ankara"]}, {"event": "purchase", "op": "not_occurred", "within_days": 90}]}`,
		seedtest.LapsedOutsideBigCitiesSQL,
	},
}

func TestCompiledRuleMatchesReferenceSQL(t *testing.T) {
	ctx := context.Background()
	pool := seededPool(t)
	var smsFiltered, emailFiltered bool

	for _, test := range referenceCases {
		t.Run(test.name, func(t *testing.T) {
			want := queryAudience(t, pool, test.referenceSQL)
			if len(want) == 0 {
				t.Fatal("reference audience is empty; the comparison would prove nothing")
			}

			predicate := mustCompile(t, test.rule)
			got := queryAudience(t, pool,
				"SELECT u.id, "+SMSEligibleSQL+", "+EmailEligibleSQL+" FROM users u WHERE "+predicate.SQL,
				predicate.Args...)
			if !maps.Equal(got, want) {
				t.Fatalf("compiled rule returned %d users, reference %d; sets or eligibility differ",
					len(got), len(want))
			}

			rule, _ := Parse([]byte(test.rule))
			counts, err := Count(ctx, pool, rule)
			if err != nil {
				t.Fatalf("count: %v", err)
			}
			if wantCounts := countsOf(want); counts != wantCounts {
				t.Fatalf("counts = %+v, want %+v", counts, wantCounts)
			}
			smsFiltered = smsFiltered || counts.SMSEligible < counts.Matched
			emailFiltered = emailFiltered || counts.EmailEligible < counts.Matched
			t.Logf("%+v", counts)
		})
	}

	// Without a user the consent filters exclude, equal eligibility would not
	// show that the filters run at all.
	if !smsFiltered || !emailFiltered {
		t.Fatalf("no reference audience has users excluded by consent (sms %v, email %v)",
			smsFiltered, emailFiltered)
	}
}

func TestCountRunsInReadOnlyTransactionWithTimeout(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)
	config, err := pgxpool.ParseConfig(database.URL)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	recorder := &statementRecorder{}
	config.ConnConfig.Tracer = recorder
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("open traced pool: %v", err)
	}
	t.Cleanup(pool.Close)

	rule, ruleErrors := Parse([]byte(sampleBriefRule))
	if len(ruleErrors) > 0 {
		t.Fatalf("parse: %+v", ruleErrors)
	}
	if _, err := Count(ctx, pool, rule); err != nil {
		t.Fatalf("count: %v", err)
	}

	statements := recorder.statements()
	if len(statements) != 4 ||
		!strings.Contains(strings.ToLower(statements[0]), "read only") ||
		statements[1] != statementTimeoutSQL ||
		!strings.HasPrefix(statements[2], "SELECT count(*)") ||
		statements[3] != "commit" {
		t.Fatalf("statements = %q, want begin read only, statement timeout, count, commit", statements)
	}
}

// statementRecorder is a pgx.QueryTracer that keeps the SQL of every
// statement the pool runs.
type statementRecorder struct {
	mutex sync.Mutex
	sql   []string
}

func (r *statementRecorder) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.sql = append(r.sql, data.SQL)
	return ctx
}

func (r *statementRecorder) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (r *statementRecorder) statements() []string {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	return slices.Clone(r.sql)
}

func TestSecurityGateValueInjectionAgainstDatabase(t *testing.T) {
	ctx := context.Background()
	pool := seededPool(t)
	before := tableCounts(t, pool)

	for _, payload := range valuePayloads {
		t.Run(payload, func(t *testing.T) {
			rule, errors := Parse([]byte(cityValue(payload)))
			if len(errors) > 0 {
				t.Fatalf("parse: %+v", errors)
			}
			counts, err := Count(ctx, pool, rule)
			if err != nil {
				t.Fatalf("count: %v", err)
			}
			if counts != (Counts{}) {
				t.Fatalf("payload matched users: %+v", counts)
			}
		})
	}

	if after := tableCounts(t, pool); after != before {
		t.Fatalf("table counts changed: before %v, after %v", before, after)
	}
}

func TestReadOnlyRejectsWrites(t *testing.T) {
	ctx := context.Background()
	pool := seededPool(t)

	err := readOnly(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM users")
		return err
	})
	var pgError *pgconn.PgError
	if !errors.As(err, &pgError) || pgError.Code != "25006" {
		t.Fatalf("write in read-only transaction: error = %v, want SQLSTATE 25006", err)
	}

	err = readOnly(ctx, pool, func(tx pgx.Tx) error {
		var timeout string
		if err := tx.QueryRow(ctx, "SHOW statement_timeout").Scan(&timeout); err != nil {
			return err
		}
		if timeout != "5s" {
			t.Errorf("statement_timeout = %q, want 5s", timeout)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("show statement_timeout: %v", err)
	}
}

func seededPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	database := storetest.NewDB(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return database.Pool
}

func queryAudience(t *testing.T, pool *pgxpool.Pool, query string, args ...any) map[int64]eligibility {
	t.Helper()
	rows, err := pool.Query(context.Background(), query, args...)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	audience := make(map[int64]eligibility)
	for rows.Next() {
		var id int64
		var user eligibility
		if err := rows.Scan(&id, &user.sms, &user.email); err != nil {
			t.Fatalf("scan: %v", err)
		}
		audience[id] = user
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return audience
}

func countsOf(audience map[int64]eligibility) Counts {
	counts := Counts{Matched: int64(len(audience))}
	for _, user := range audience {
		if user.sms {
			counts.SMSEligible++
		}
		if user.email {
			counts.EmailEligible++
		}
	}
	return counts
}

func tableCounts(t *testing.T, pool *pgxpool.Pool) [2]int64 {
	t.Helper()
	var counts [2]int64
	err := pool.QueryRow(context.Background(),
		"SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM user_events)").Scan(&counts[0], &counts[1])
	if err != nil {
		t.Fatalf("table counts: %v", err)
	}
	return counts
}
