package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/store/storetest"
)

const ankaraRule = `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`

type testUser struct {
	first, last, city string
	sms, email        bool
	noPhone, noEmail  bool
}

func addUser(t *testing.T, pool *pgxpool.Pool, user testUser) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(context.Background(),
		`INSERT INTO users (first_name, last_name, city, sms_opt_in, email_opt_in) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		user.first, user.last, user.city, user.sms, user.email).Scan(&id)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if !user.noPhone {
		mustExec(t, pool, `UPDATE users SET phone = $2 WHERE id = $1`, id, phoneOf(id))
	}
	if !user.noEmail {
		mustExec(t, pool, `UPDATE users SET email = $2 WHERE id = $1`, id, emailOf(id))
	}
	return id
}

func phoneOf(id int64) string { return fmt.Sprintf("+9055500%05d", id) }
func emailOf(id int64) string { return fmt.Sprintf("user%d@example.com", id) }

func mustExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// createContentReady returns a campaign that waits for approval.
func createContentReady(t *testing.T, pool *pgxpool.Pool, rule string, written content.Content) int64 {
	t.Helper()
	ctx := context.Background()
	created := createDraft(t, pool)
	if err := campaign.SaveSegment(ctx, pool, created.ID, campaign.Segment{Rule: json.RawMessage(rule)}); err != nil {
		t.Fatalf("SaveSegment: %v", err)
	}
	if err := campaign.SaveContent(ctx, pool, created.ID, written); err != nil {
		t.Fatalf("SaveContent: %v", err)
	}
	return created.ID
}

type messageRow struct {
	Channel, Recipient       string
	UserID                   int64
	Subject, Preheader, Body string
	Status                   string
	Attempts                 int
}

func readMessages(t *testing.T, pool *pgxpool.Pool, id int64) []messageRow {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT channel, recipient, user_id, coalesce(rendered_subject, ''), coalesce(rendered_preheader, ''),
		        rendered_body, status, attempts
		 FROM messages WHERE campaign_id = $1 ORDER BY user_id, channel DESC`, id)
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[messageRow])
	if err != nil {
		t.Fatalf("read messages: %v", err)
	}
	return found
}

func requireStillContentReady(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	if got := readRow(t, pool, id).Status; got != "content_ready" {
		t.Errorf("status = %q, want content_ready", got)
	}
	if got := readMessages(t, pool, id); len(got) != 0 {
		t.Errorf("messages = %+v, want none", got)
	}
}

func TestApproveWritesOneRowPerRecipientAndChannel(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	both := addUser(t, pool, testUser{first: "Ayşe", last: "Kaya", city: "Ankara", sms: true, email: true})
	smsOnly := addUser(t, pool, testUser{first: " ", last: "Demir", city: "Ankara", sms: true})
	emailOnly := addUser(t, pool, testUser{first: "Ali", last: "", city: "Ankara", email: true})
	addUser(t, pool, testUser{first: "Can", last: "Ak", city: "Ankara"})
	addUser(t, pool, testUser{first: "Ece", last: "Ak", city: "İzmir", sms: true, email: true})
	id := createContentReady(t, pool, ankaraRule, content.Content{
		SMS:   content.SMS{Body: "Merhaba {{first_name}}"},
		Email: content.Email{Subject: "{{first_name}} için", Preheader: "{{city}} fırsatı", Body: "Sayın {{last_name}},\nfırsat."},
	})

	if err := campaign.Approve(context.Background(), pool, id); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	want := []messageRow{
		{"sms", phoneOf(both), both, "", "", "Merhaba Ayşe", "queued", 0},
		{"email", emailOf(both), both, "Ayşe için", "Ankara fırsatı", "Sayın Kaya,\nfırsat.", "queued", 0},
		{"sms", phoneOf(smsOnly), smsOnly, "", "", "Merhaba değerli müşterimiz", "queued", 0},
		{"email", emailOf(emailOnly), emailOnly, "Ali için", "Ankara fırsatı", "Sayın müşterimiz,\nfırsat.", "queued", 0},
	}
	if got := readMessages(t, pool, id); !equalSlices(got, want) {
		t.Fatalf("messages = %+v, want %+v", got, want)
	}
	var approved bool
	if err := pool.QueryRow(context.Background(),
		`SELECT approved_at IS NOT NULL FROM campaigns WHERE id = $1 AND status = 'sending'`, id).Scan(&approved); err != nil || !approved {
		t.Fatalf("approved_at set in sending = %v (%v)", approved, err)
	}
}

func equalSlices[T comparable](left, right []T) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func TestApproveMatchesTheShownCounts(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	for index := range 40 {
		addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: index%2 == 0, email: index%3 == 0,
			noPhone: index%4 == 0, noEmail: index%9 == 0})
	}
	rule, ruleErrors := segment.Parse([]byte(ankaraRule))
	if len(ruleErrors) > 0 {
		t.Fatalf("parse rule: %+v", ruleErrors)
	}
	counts, err := segment.Count(context.Background(), pool, rule)
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
	if err := campaign.Approve(context.Background(), pool, id); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	got := detail(t, pool, id).Delivery
	if got == nil || got.SMS.Total != counts.SMSEligible || got.Email.Total != counts.EmailEligible {
		t.Fatalf("delivery = %+v, want the totals of %+v", got, counts)
	}
}

func TestConcurrentApprovalsLetOneThrough(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	for range 30 {
		addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true, email: true})
	}
	id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
	const callers = 6
	results := make([]error, callers)
	start := make(chan struct{})
	var group sync.WaitGroup
	for index := range callers {
		group.Go(func() {
			<-start
			results[index] = campaign.Approve(context.Background(), pool, id)
		})
	}
	close(start)
	group.Wait()

	approved := 0
	for _, err := range results {
		switch {
		case err == nil:
			approved++
		case !errors.Is(err, campaign.ErrConflict):
			t.Errorf("Approve = %v, want nil or ErrConflict", err)
		}
	}
	if approved != 1 {
		t.Fatalf("%d approvals succeeded, want 1", approved)
	}
	if got := len(readMessages(t, pool, id)); got != 60 {
		t.Fatalf("messages = %d, want 60", got)
	}
}

func TestMessagesCannotRepeatARecipient(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true})
	id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
	if err := campaign.Approve(context.Background(), pool, id); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	_, err := pool.Exec(context.Background(),
		`INSERT INTO messages (campaign_id, channel, user_id, recipient, rendered_body)
		 SELECT campaign_id, channel, user_id, recipient, rendered_body FROM messages`)
	var pgError *pgconn.PgError
	if !errors.As(err, &pgError) || pgError.ConstraintName != "messages_once_per_recipient" {
		t.Fatalf("second row error = %v, want a violation of messages_once_per_recipient", err)
	}
}

func TestApproveCountsRecipientsOverAChannelLimit(t *testing.T) {
	long := strings.Repeat("ş", 60)
	tests := []struct {
		name    string
		written content.Content
	}{
		{"sms", content.Content{SMS: content.SMS{Body: "{{first_name}} " + strings.Repeat("a", 110)},
			Email: content.Email{Subject: "Konu", Preheader: "Ön", Body: "Gövde"}}},
		{"subject", content.Content{SMS: content.SMS{Body: "Merhaba"},
			Email: content.Email{Subject: "{{first_name}} " + strings.Repeat("a", 30), Preheader: "Ön", Body: "Gövde"}}},
		{"both", content.Content{SMS: content.SMS{Body: "{{first_name}} " + strings.Repeat("a", 110)},
			Email: content.Email{Subject: "{{first_name}} " + strings.Repeat("a", 30), Preheader: "Ön", Body: "Gövde"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			addUser(t, pool, testUser{first: "Ayşe", last: "B", city: "Ankara", sms: true, email: true})
			for range 2 {
				addUser(t, pool, testUser{first: long, last: "B", city: "Ankara", sms: true, email: true})
			}
			addUser(t, pool, testUser{first: long, last: "B", city: "Ankara"})
			id := createContentReady(t, pool, ankaraRule, test.written)

			err := campaign.Approve(context.Background(), pool, id)
			var overflow *campaign.OverflowError
			if !errors.As(err, &overflow) || overflow.Recipients != 2 {
				t.Fatalf("Approve = %v, want an OverflowError with 2 recipients", err)
			}
			requireStillContentReady(t, pool, id)
		})
	}
}

// A too long name matters only on a channel the user is reached on.
func TestApproveIgnoresAnOverflowOnAChannelWithoutConsent(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	addUser(t, pool, testUser{first: strings.Repeat("ş", 60), last: "B", city: "Ankara", email: true})
	id := createContentReady(t, pool, ankaraRule, content.Content{
		SMS:   content.SMS{Body: "{{first_name}} " + strings.Repeat("a", 110)},
		Email: content.Email{Subject: "Konu", Preheader: "Ön", Body: "Gövde"},
	})
	if err := campaign.Approve(context.Background(), pool, id); err != nil {
		t.Fatalf("Approve: %v", err)
	}
}

func TestApproveRejectsAnEmptyAudience(t *testing.T) {
	for name, user := range map[string]testUser{
		"nobody matches":   {first: "A", last: "B", city: "İzmir", sms: true, email: true},
		"nobody consented": {first: "A", last: "B", city: "Ankara"},
		"no address":       {first: "A", last: "B", city: "Ankara", sms: true, email: true, noPhone: true, noEmail: true},
	} {
		t.Run(name, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			addUser(t, pool, user)
			id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
			if err := campaign.Approve(context.Background(), pool, id); !errors.Is(err, campaign.ErrAudienceEmpty) {
				t.Fatalf("Approve = %v, want ErrAudienceEmpty", err)
			}
			requireStillContentReady(t, pool, id)
		})
	}
	t.Run("no users", func(t *testing.T) {
		pool := storetest.NewDB(t).Pool
		id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
		if err := campaign.Approve(context.Background(), pool, id); !errors.Is(err, campaign.ErrAudienceEmpty) {
			t.Fatalf("Approve = %v, want ErrAudienceEmpty", err)
		}
		requireStillContentReady(t, pool, id)
	})
}

func TestApproveRechecksTheStoredContent(t *testing.T) {
	for _, body := range []string{"Merhaba {{phone}}", "Merhaba [MÜŞTERİ ADI]", "Merhaba {first_name}", "https://evil.example.com"} {
		t.Run(body, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true})
			id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
			mustExec(t, pool, `UPDATE campaign_contents SET sms_body = $2 WHERE campaign_id = $1`, id, body)
			if err := campaign.Approve(context.Background(), pool, id); !errors.Is(err, campaign.ErrInvalidContent) {
				t.Fatalf("Approve = %v, want ErrInvalidContent", err)
			}
			requireStillContentReady(t, pool, id)
		})
	}
}

func TestApproveRechecksTheStoredRule(t *testing.T) {
	for name, rule := range map[string]string{
		"not a rule":   `{"sql": "true"}`,
		"unknown city": `{"all": [{"attribute": "city", "op": "neq", "value": "Atlantis"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true})
			id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
			mustExec(t, pool, `UPDATE campaigns SET segment_rule = $2::jsonb WHERE id = $1`, id, rule)
			if err := campaign.Approve(context.Background(), pool, id); !errors.Is(err, campaign.ErrInvalidRule) {
				t.Fatalf("Approve = %v, want ErrInvalidRule", err)
			}
			requireStillContentReady(t, pool, id)
		})
	}
}

func TestApproveOfAnUnknownCampaign(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	if err := campaign.Approve(context.Background(), pool, 1); !errors.Is(err, campaign.ErrNotFound) {
		t.Fatalf("Approve = %v, want ErrNotFound", err)
	}
}

func TestDeliveryIsNilBeforeApproval(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
	if got := detail(t, pool, id).Delivery; got != nil {
		t.Fatalf("delivery = %+v, want nil", got)
	}
}

func TestDeliveryCountsEveryStatus(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	for range 10 {
		addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true})
	}
	id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
	if err := campaign.Approve(context.Background(), pool, id); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got := detail(t, pool, id).Delivery; got == nil || got.SMS != (campaign.ChannelCounts{Total: 10, Queued: 10}) ||
		got.Email != (campaign.ChannelCounts{}) {
		t.Fatalf("delivery = %+v, want 10 queued SMS and no email", got)
	}
	setStatuses := func(status string, count int) {
		mustExec(t, pool, `UPDATE messages SET status = $1,
		    claim_id = CASE WHEN $1 = 'sending' THEN gen_random_uuid() END,
		    locked_until = CASE WHEN $1 = 'sending' THEN now() + interval '1 minute' END
		  WHERE id IN (SELECT id FROM messages WHERE status = 'queued' LIMIT $2)`, status, count)
	}
	setStatuses("sending", 3)
	setStatuses("sent", 2)
	setStatuses("failed", 1)
	mustExec(t, pool, `UPDATE messages SET attempts = 2, next_attempt_at = now() + interval '1 hour' WHERE status = 'queued'`)
	if got := detail(t, pool, id).Delivery.SMS; got != (campaign.ChannelCounts{Total: 10, Queued: 7, Sent: 2, Failed: 1}) {
		t.Fatalf("sms = %+v, want 7 queued, 2 sent, 1 failed of 10", got)
	}
}

func TestFinishDelivered(t *testing.T) {
	tests := []struct {
		name     string
		statuses []string
		want     string
	}{
		{"all sent", []string{"sent", "sent"}, "completed"},
		{"one sent", []string{"failed", "sent"}, "completed"},
		{"none sent", []string{"failed", "failed"}, "failed"},
		{"one queued", []string{"sent", "queued"}, "sending"},
		{"one being sent", []string{"sent", "sending"}, "sending"},
		{"only failed and queued", []string{"failed", "queued"}, "sending"},
	}
	pool := storetest.NewDB(t).Pool
	for range 2 {
		addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true})
	}
	ids := make([]int64, len(tests))
	for index, test := range tests {
		ids[index] = createContentReady(t, pool, ankaraRule, sampleContent("x"))
		if err := campaign.Approve(context.Background(), pool, ids[index]); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		for _, status := range test.statuses {
			if status == "queued" {
				continue
			}
			mustExec(t, pool, `UPDATE messages SET status = $2::text,
			    claim_id = CASE WHEN $2 = 'sending' THEN gen_random_uuid() END,
			    locked_until = CASE WHEN $2 = 'sending' THEN now() END
			  WHERE id = (SELECT id FROM messages WHERE campaign_id = $1 AND status = 'queued' LIMIT 1)`, ids[index], status)
		}
	}
	waiting := createContentReady(t, pool, ankaraRule, sampleContent("x"))

	finished, err := campaign.FinishDelivered(context.Background(), pool)
	if err != nil || finished != 3 {
		t.Fatalf("FinishDelivered = %d, %v; want 3 campaigns", finished, err)
	}
	for index, test := range tests {
		if got := readRow(t, pool, ids[index]).Status; got != test.want {
			t.Errorf("%s: status = %q, want %q", test.name, got, test.want)
		}
	}
	if got := readRow(t, pool, waiting).Status; got != "content_ready" {
		t.Errorf("unapproved campaign status = %q, want content_ready", got)
	}
	if again, err := campaign.FinishDelivered(context.Background(), pool); err != nil || again != 0 {
		t.Fatalf("second FinishDelivered = %d, %v; want 0", again, err)
	}
}

func TestFinishedCampaignsCannotChange(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	for _, status := range []string{"sending", "completed", "failed"} {
		id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
		mustExec(t, pool, `UPDATE campaigns SET status = $2 WHERE id = $1`, id, status)
		if err := campaign.SaveContent(context.Background(), pool, id, sampleContent("y")); !errors.Is(err, campaign.ErrConflict) {
			t.Errorf("SaveContent in %s = %v, want ErrConflict", status, err)
		}
		if err := campaign.SaveSegment(context.Background(), pool, id, campaign.Segment{Rule: json.RawMessage(ankaraRule)}); !errors.Is(err, campaign.ErrConflict) {
			t.Errorf("SaveSegment in %s = %v, want ErrConflict", status, err)
		}
	}
}
