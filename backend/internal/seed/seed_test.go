package seed

import (
	"context"
	"errors"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/seed/seedtest"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestRunCounts(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)

	stats, err := Run(ctx, database.Pool, time.Now())
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if stats.Users != UserCount {
		t.Fatalf("stats.Users = %d, want %d", stats.Users, UserCount)
	}

	var users, withEmail, withPhone, smsOptIn, emailOptIn, istanbul, events, longestFirstName int64
	err = database.Pool.QueryRow(ctx, `
		SELECT count(*),
		       count(email),
		       count(phone),
		       count(*) FILTER (WHERE sms_opt_in),
		       count(*) FILTER (WHERE email_opt_in),
		       count(*) FILTER (WHERE city = 'İstanbul'),
		       (SELECT count(*) FROM user_events),
		       max(char_length(first_name))
		FROM users`,
	).Scan(&users, &withEmail, &withPhone, &smsOptIn, &emailOptIn, &istanbul, &events, &longestFirstName)
	if err != nil {
		t.Fatalf("count: %v", err)
	}

	if users != UserCount {
		t.Errorf("users = %d, want %d", users, UserCount)
	}
	if events != stats.Events || events == 0 {
		t.Errorf("events = %d, stats.Events = %d", events, stats.Events)
	}
	assertShare(t, "email present", withEmail, users, 0.90)
	assertShare(t, "phone present", withPhone, users, 0.85)
	assertShare(t, "sms opt-in", smsOptIn, users, 0.60)
	assertShare(t, "email opt-in", emailOptIn, users, 0.70)
	assertShare(t, "İstanbul", istanbul, users, 0.35)
	if longestFirstName < 25 {
		t.Errorf("longest first name = %d runes, want at least one long name for SMS limit tests", longestFirstName)
	}
}

func TestRunSampleBriefAudienceIsNotEmpty(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)
	if _, err := Run(ctx, database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rows, err := database.Pool.Query(ctx, seedtest.SampleBriefAudienceSQL)
	if err != nil {
		t.Fatalf("audience query: %v", err)
	}
	defer rows.Close()

	var matched, smsEligible, emailEligible int
	for rows.Next() {
		var id int64
		var sms, email bool
		if err := rows.Scan(&id, &sms, &email); err != nil {
			t.Fatalf("scan: %v", err)
		}
		matched++
		if sms {
			smsEligible++
		}
		if email {
			emailEligible++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	t.Logf("sample brief audience: matched=%d sms=%d email=%d", matched, smsEligible, emailEligible)
	if matched == 0 || smsEligible == 0 || emailEligible == 0 {
		t.Fatalf("sample brief audience is empty: matched=%d sms=%d email=%d", matched, smsEligible, emailEligible)
	}
	if smsEligible >= matched || emailEligible >= matched {
		t.Fatalf("consent filter removed nobody: matched=%d sms=%d email=%d", matched, smsEligible, emailEligible)
	}
}

// goldenFingerprint pins the seed output for the fixed time in TestRunIsDeterministic.
const goldenFingerprint = "18a2a2d9e7b38b6673940e965fafe8d3"

func TestRunIsDeterministic(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	fingerprint := func() string {
		database := storetest.NewDB(t)
		if _, err := Run(ctx, database.Pool, now); err != nil {
			t.Fatalf("seed: %v", err)
		}
		var hash string
		err := database.Pool.QueryRow(ctx, `
			SELECT md5(
			  (SELECT string_agg(concat_ws('|', id, first_name, last_name, email, phone, city,
			                               sms_opt_in, email_opt_in, extract(epoch FROM created_at)), ';' ORDER BY id) FROM users)
			  || '#' ||
			  (SELECT string_agg(concat_ws('|', id, user_id, type, extract(epoch FROM occurred_at)), ';' ORDER BY id) FROM user_events)
			)`,
		).Scan(&hash)
		if err != nil {
			t.Fatalf("fingerprint: %v", err)
		}
		return hash
	}

	first, second := fingerprint(), fingerprint()
	if first != second {
		t.Fatalf("seed is not deterministic: %s != %s", first, second)
	}
	if first != goldenFingerprint {
		t.Fatalf("seed output changed: fingerprint %s, golden %s; eval fixtures built on the seed "+
			"must be regenerated before updating goldenFingerprint", first, goldenFingerprint)
	}
}

func TestRunRefusesNonEmptyDatabase(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)
	if _, err := Run(ctx, database.Pool, time.Now()); err != nil {
		t.Fatalf("first seed: %v", err)
	}

	if _, err := Run(ctx, database.Pool, time.Now()); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("second seed error = %v, want ErrNotEmpty", err)
	}

	var users int64
	if err := database.Pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
		t.Fatalf("count: %v", err)
	}
	if users != UserCount {
		t.Fatalf("users after second seed = %d, want %d", users, UserCount)
	}
}

func TestResetDeletesCampaignsAndSeedsAgain(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)
	oldNow := time.Now().Add(-10 * 24 * time.Hour)
	newNow := time.Now().UTC().Truncate(time.Second)
	if _, err := Run(ctx, database.Pool, oldNow); err != nil {
		t.Fatalf("seed: %v", err)
	}
	var oldID int64
	if err := database.Pool.QueryRow(ctx, `
		WITH campaign AS (
			INSERT INTO campaigns (brief) VALUES ('old') RETURNING id
		), content AS (
			INSERT INTO campaign_contents (campaign_id, sms_body, email_subject, email_preheader, email_body)
			SELECT id, 'a', 'b', 'c', 'd' FROM campaign
		), call AS (
			INSERT INTO llm_calls (campaign_id, kind, attempt, model, prompt_version, raw_output, stop_reason,
			                       validation_errors, passed, error_kind, latency_ms, input_tokens, output_tokens)
			SELECT id, 'segment', 1, 'm', 'v', '', '', '[]', true, '', 0, 0, 0 FROM campaign
		), message AS (
			INSERT INTO messages (campaign_id, channel, user_id, recipient, rendered_body)
			SELECT id, 'sms', 1, '+905550000000', 'a' FROM campaign
		)
		SELECT id FROM campaign`,
	).Scan(&oldID); err != nil {
		t.Fatalf("insert campaign: %v", err)
	}

	stats, err := Reset(ctx, database.Pool, newNow)
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if stats.Users != UserCount || stats.Events == 0 {
		t.Errorf("stats = %+v, want %d users and some events", stats, UserCount)
	}

	for _, table := range []string{"campaigns", "campaign_contents", "llm_calls", "messages"} {
		var rows int64
		if err := database.Pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&rows); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if rows != 0 {
			t.Errorf("%s has %d rows after reset, want 0", table, rows)
		}
	}

	fresh := storetest.NewDB(t)
	if _, err := Run(ctx, fresh.Pool, newNow); err != nil {
		t.Fatalf("seed fresh: %v", err)
	}
	const newestEvent = "SELECT count(*), max(occurred_at) FROM user_events"
	var resetCount, freshCount int64
	var resetNewest, freshNewest time.Time
	if err := database.Pool.QueryRow(ctx, newestEvent).Scan(&resetCount, &resetNewest); err != nil {
		t.Fatalf("events after reset: %v", err)
	}
	if err := fresh.Pool.QueryRow(ctx, newestEvent).Scan(&freshCount, &freshNewest); err != nil {
		t.Fatalf("events of a fresh seed: %v", err)
	}
	if resetCount != freshCount || !resetNewest.Equal(freshNewest) {
		t.Errorf("events after reset = %d, newest %s; want those of a fresh seed: %d, newest %s",
			resetCount, resetNewest, freshCount, freshNewest)
	}

	var newID int64
	if err := database.Pool.QueryRow(ctx,
		"INSERT INTO campaigns (brief) VALUES ('new') RETURNING id").Scan(&newID); err != nil {
		t.Fatalf("insert campaign after reset: %v", err)
	}
	if newID <= oldID {
		t.Errorf("campaign id after reset = %d, want more than %d: an old address must not open a new campaign", newID, oldID)
	}
}

func TestEventOffsetsAvoidWindowBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	_, events := generate(now)
	for _, generated := range events {
		offset := now.Sub(generated.occurredAt)
		if offset <= 0 || offset > eventWindow {
			t.Fatalf("event %d offset %s outside (0, %s]", generated.id, offset, eventWindow)
		}
		if !awayFromBoundaries(offset) {
			t.Fatalf("event %d offset %s is within a day of a window boundary", generated.id, offset)
		}
	}
}

func assertShare(t *testing.T, name string, count, total int64, want float64) {
	t.Helper()
	got := float64(count) / float64(total)
	if got < want-0.03 || got > want+0.03 {
		t.Errorf("%s share = %.3f, want %.2f ± 0.03", name, got, want)
	}
}
