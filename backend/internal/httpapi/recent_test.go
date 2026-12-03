package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/store/storetest"
)

var recentPhoneSequence atomic.Int64

type recentCounts struct {
	Total  int64 `json:"total"`
	Queued int64 `json:"queued"`
	Sent   int64 `json:"sent"`
	Failed int64 `json:"failed"`
}

type recentDelivery struct {
	SMS   recentCounts `json:"sms"`
	Email recentCounts `json:"email"`
}

type recentItem struct {
	ID         int64           `json:"id"`
	BriefStart string          `json:"brief_start"`
	Status     string          `json:"status"`
	CreatedAt  string          `json:"created_at"`
	Delivery   *recentDelivery `json:"delivery"`
}

type recentResponse struct {
	Campaigns []recentItem `json:"campaigns"`
}

func recentRouter(pool *pgxpool.Pool) http.Handler {
	return newTestRouter(pool, &fakeSegmenter{}, llm.ModeMock, nil)
}

func getRecent(t *testing.T, pool *pgxpool.Pool) recentResponse {
	t.Helper()
	recorder := sendRequest(recentRouter(pool), http.MethodGet, "/api/campaigns/recent", "", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	var body recentResponse
	decodeStrict(t, recorder, &body)
	return body
}

func recentSetStatus(t *testing.T, pool *pgxpool.Pool, id int64, status string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE campaigns SET status = $2 WHERE id = $1`, id, status); err != nil {
		t.Fatalf("set status %q on campaign %d: %v", status, id, err)
	}
}

func recentAddMessages(t *testing.T, pool *pgxpool.Pool, campaignID int64, channel, status string, count int) {
	t.Helper()
	ctx := context.Background()
	base := 5550000000 + recentPhoneSequence.Add(1)*1000
	rows, err := pool.Query(ctx,
		`INSERT INTO users (first_name, last_name, city, phone, email, sms_opt_in, email_opt_in)
		 SELECT 'A', 'B', 'Ankara', '+90' || ($1::bigint + n), gen_random_uuid() || '@example.com', true, true
		 FROM generate_series(1, $2::int) n
		 RETURNING id`, base, count)
	if err != nil {
		t.Fatalf("insert users: %v", err)
	}
	defer rows.Close()
	var userIDs []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan user id: %v", err)
		}
		userIDs = append(userIDs, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read user ids: %v", err)
	}
	rows.Close()
	if _, err := pool.Exec(ctx,
		`INSERT INTO messages (campaign_id, channel, user_id, recipient, rendered_subject,
		                       rendered_preheader, rendered_body, status, claim_id, locked_until)
		 SELECT $1::bigint, $2::text, u, 'recipient',
		        CASE WHEN $2::text = 'email' THEN 'subject' END,
		        CASE WHEN $2::text = 'email' THEN 'preheader' END,
		        'body', $3::text,
		        CASE WHEN $3::text = 'sending' THEN gen_random_uuid() END,
		        CASE WHEN $3::text = 'sending' THEN now() + interval '1 minute' END
		 FROM unnest($4::bigint[]) u`,
		campaignID, channel, status, userIDs); err != nil {
		t.Fatalf("insert %d %s %s messages: %v", count, channel, status, err)
	}
}

func TestRecentEmptyReturnsEmptyArrayNotNull(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	recorder := sendRequest(recentRouter(pool), http.MethodGet, "/api/campaigns/recent", "", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	fields := requireKeys(t, recorder.Body.String(), "campaigns")
	if got := strings.TrimSpace(string(fields["campaigns"])); got != "[]" {
		t.Fatalf("campaigns = %s, want []", got)
	}
}

func TestRecentItemHasExactKeysAndValuesNewestFirst(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	// The lower id gets the newer created_at: ordering is by created_at, not id.
	newer := insertCampaign(t, pool, "Yeni kampanya")
	older := insertCampaign(t, pool, "Eski kampanya")
	olderAt := time.Date(2025, 5, 2, 13, 14, 15, 0, time.UTC)
	newerAt := time.Date(2025, 5, 3, 13, 14, 15, 0, time.UTC)
	for id, at := range map[int64]time.Time{older: olderAt, newer: newerAt} {
		if _, err := pool.Exec(context.Background(),
			`UPDATE campaigns SET created_at = $2 WHERE id = $1`, id, at); err != nil {
			t.Fatalf("set created_at: %v", err)
		}
	}

	recorder := sendRequest(recentRouter(pool), http.MethodGet, "/api/campaigns/recent", "", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	var raw struct {
		Campaigns []json.RawMessage `json:"campaigns"`
	}
	decodeStrict(t, recorder, &raw)
	if len(raw.Campaigns) != 2 {
		t.Fatalf("got %d campaigns, want 2; body %s", len(raw.Campaigns), recorder.Body.String())
	}
	for _, item := range raw.Campaigns {
		requireKeys(t, string(item), "id", "brief_start", "status", "created_at", "delivery")
	}

	body := getRecent(t, pool)
	first, second := body.Campaigns[0], body.Campaigns[1]
	if first.ID != newer || second.ID != older {
		t.Fatalf("ids = [%d %d], want [%d %d]", first.ID, second.ID, newer, older)
	}
	if first.BriefStart != "Yeni kampanya" || first.Status != "draft" {
		t.Errorf("first = %+v, want brief_start %q and status draft", first, "Yeni kampanya")
	}
	parsed, err := time.Parse(time.RFC3339, first.CreatedAt)
	if err != nil {
		t.Fatalf("created_at %q is not RFC3339: %v", first.CreatedAt, err)
	}
	if !parsed.Equal(newerAt) {
		t.Errorf("created_at = %v, want %v", parsed, newerAt)
	}
}

func TestRecentDeliveryIsNullBeforeApproval(t *testing.T) {
	for _, state := range []string{"draft", "audience_ready", "content_ready"} {
		t.Run(state, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			inState(t, pool, state, "Brief "+state)

			recorder := sendRequest(recentRouter(pool), http.MethodGet, "/api/campaigns/recent", "", nil)
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
			}
			var raw struct {
				Campaigns []json.RawMessage `json:"campaigns"`
			}
			decodeStrict(t, recorder, &raw)
			if len(raw.Campaigns) != 1 {
				t.Fatalf("got %d campaigns, want 1", len(raw.Campaigns))
			}
			fields := requireKeys(t, string(raw.Campaigns[0]), "id", "brief_start", "status", "created_at", "delivery")
			if got := strings.TrimSpace(string(fields["delivery"])); got != "null" {
				t.Errorf("delivery = %s, want null", got)
			}
			var status string
			if err := json.Unmarshal(fields["status"], &status); err != nil || status != state {
				t.Errorf("status = %s, want %q", fields["status"], state)
			}
		})
	}
}

func TestRecentDeliveryCountsAfterApproval(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	sending := insertCampaign(t, pool, "Gonderiliyor")
	other := insertCampaign(t, pool, "Baska kampanya")
	recentSetStatus(t, pool, sending, "sending")
	recentSetStatus(t, pool, other, "completed")

	recentAddMessages(t, pool, sending, "sms", "queued", 2)
	recentAddMessages(t, pool, sending, "sms", "sending", 1)
	recentAddMessages(t, pool, sending, "sms", "sent", 3)
	recentAddMessages(t, pool, sending, "sms", "failed", 1)
	recentAddMessages(t, pool, other, "email", "sent", 4)
	recentAddMessages(t, pool, other, "sms", "failed", 2)

	byID := map[int64]recentItem{}
	for _, item := range getRecent(t, pool).Campaigns {
		byID[item.ID] = item
	}

	first := byID[sending]
	if first.Delivery == nil {
		t.Fatal("sending campaign: delivery is null")
	}
	wantSMS := recentCounts{Total: 7, Queued: 3, Sent: 3, Failed: 1}
	if first.Delivery.SMS != wantSMS {
		t.Errorf("sending sms = %+v, want %+v", first.Delivery.SMS, wantSMS)
	}
	if first.Delivery.Email != (recentCounts{}) {
		t.Errorf("sending email = %+v, want zeros", first.Delivery.Email)
	}

	second := byID[other]
	if second.Delivery == nil {
		t.Fatal("completed campaign: delivery is null")
	}
	if want := (recentCounts{Total: 2, Failed: 2}); second.Delivery.SMS != want {
		t.Errorf("completed sms = %+v, want %+v", second.Delivery.SMS, want)
	}
	if want := (recentCounts{Total: 4, Sent: 4}); second.Delivery.Email != want {
		t.Errorf("completed email = %+v, want %+v", second.Delivery.Email, want)
	}

	recorder := sendRequest(recentRouter(pool), http.MethodGet, "/api/campaigns/recent", "", nil)
	var raw struct {
		Campaigns []struct {
			Delivery json.RawMessage `json:"delivery"`
		} `json:"campaigns"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	deliveryFields := requireKeys(t, string(raw.Campaigns[0].Delivery), "sms", "email")
	requireKeys(t, string(deliveryFields["sms"]), "total", "queued", "sent", "failed")
	requireKeys(t, string(deliveryFields["email"]), "total", "queued", "sent", "failed")
}

func TestRecentBriefStartIsCollapsedTrimmedAndCutAtEightyRunes(t *testing.T) {
	tests := []struct {
		name  string
		brief string
		want  string
	}{
		{name: "short brief unchanged", brief: "Kısa brief", want: "Kısa brief"},
		{
			name:  "whitespace runs collapse and edges trim",
			brief: "\n\t  Merhaba \n\n dünya\t\t! \n",
			want:  "Merhaba dünya !",
		},
		{
			name:  "exactly 80 runes unchanged",
			brief: strings.Repeat("ğ", 80),
			want:  strings.Repeat("ğ", 80),
		},
		{
			name:  "80 runes after collapsing unchanged although the raw text is longer",
			brief: strings.Repeat("ç", 40) + "\n\n\n\n\t\t  " + strings.Repeat("ü", 39),
			want:  strings.Repeat("ç", 40) + " " + strings.Repeat("ü", 39),
		},
		{
			name:  "81 runes cut to 80 with ellipsis",
			brief: strings.Repeat("ş", 81),
			want:  strings.Repeat("ş", 80) + "…",
		},
		{
			name:  "81 runes after collapsing cut to 80 with ellipsis",
			brief: strings.Repeat("ç", 40) + "\t\t" + strings.Repeat("ü", 40),
			want:  strings.Repeat("ç", 40) + " " + strings.Repeat("ü", 39) + "…",
		},
		{
			name:  "trailing space at the cut is trimmed before the ellipsis",
			brief: strings.Repeat("ş", 79) + " " + "devam eden metin",
			want:  strings.Repeat("ş", 79) + "…",
		},
		{
			name:  "long brief with newlines counts after collapsing",
			brief: strings.Repeat("İstanbul\n", 30),
			want:  strings.Repeat("İstanbul ", 8) + "İstanbul" + "…",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			insertCampaign(t, pool, test.brief)
			body := getRecent(t, pool)
			if len(body.Campaigns) != 1 {
				t.Fatalf("got %d campaigns, want 1", len(body.Campaigns))
			}
			if got := body.Campaigns[0].BriefStart; got != test.want {
				t.Errorf("brief_start = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRecentRouteDoesNotShadowCampaignDetail(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	router := recentRouter(pool)
	id := insertCampaign(t, pool, "Ayrıntı kampanyası")

	detail := sendRequest(router, http.MethodGet, "/api/campaigns/"+strconv.FormatInt(id, 10), "", nil)
	if detail.Code != http.StatusOK {
		t.Fatalf("detail status = %d, want 200; body %s", detail.Code, detail.Body.String())
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(detail.Body.Bytes(), &fields); err != nil {
		t.Fatalf("detail body is not a JSON object: %v", err)
	}
	if _, isList := fields["campaigns"]; isList {
		t.Errorf("detail body has a campaigns list: %s", detail.Body.String())
	}

	missing := sendRequest(router, http.MethodGet, "/api/campaigns/"+strconv.FormatInt(id+1000, 10), "", nil)
	requireError(t, missing, http.StatusNotFound, "campaign_not_found")
}

func TestRecentRejectsPost(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	recorder := sendRequest(recentRouter(pool), http.MethodPost, "/api/campaigns/recent", "", nil)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405; body %s", recorder.Code, recorder.Body.String())
	}
}

func TestRecentDatabaseFailureIs500InternalError(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	router := recentRouter(pool)
	pool.Close()
	recorder := sendRequest(router, http.MethodGet, "/api/campaigns/recent", "", nil)
	requireError(t, recorder, http.StatusInternalServerError, "internal_error")
}

func TestRecentReadChangesNoRows(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	draft := insertCampaign(t, pool, "Taslak")
	sending := insertCampaign(t, pool, "Gonderiliyor")
	recentSetStatus(t, pool, sending, "sending")
	recentAddMessages(t, pool, sending, "sms", "queued", 2)

	snapshot := func() string {
		var state string
		if err := pool.QueryRow(context.Background(),
			`SELECT (SELECT string_agg(c::text, '|' ORDER BY id) FROM campaigns c) || '#' ||
			        (SELECT string_agg(m::text, '|' ORDER BY id) FROM messages m)`).Scan(&state); err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		return state
	}
	before := snapshot()
	body := getRecent(t, pool)
	if len(body.Campaigns) != 2 {
		t.Fatalf("got %d campaigns, want 2 (draft %d, sending %d)", len(body.Campaigns), draft, sending)
	}
	if after := snapshot(); after != before {
		t.Errorf("rows changed by reading the list:\nbefore %s\nafter  %s", before, after)
	}
	if got := readCampaignRow(t, pool, sending).Status; got != "sending" {
		t.Errorf("status = %q, want sending", got)
	}
}
