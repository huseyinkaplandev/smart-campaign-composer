package campaign_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/store/storetest"
)

var recentPhoneSequence atomic.Int64

func recentSetStatus(t *testing.T, pool *pgxpool.Pool, id int64, status string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE campaigns SET status = $2 WHERE id = $1`, id, status); err != nil {
		t.Fatalf("set status %q on campaign %d: %v", status, id, err)
	}
}

func recentSetCreatedAt(t *testing.T, pool *pgxpool.Pool, id int64, createdAt time.Time) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE campaigns SET created_at = $2 WHERE id = $1`, id, createdAt); err != nil {
		t.Fatalf("set created_at on campaign %d: %v", id, err)
	}
}

// recentAddMessages inserts count messages of one status and channel for the
// campaign, each for a fresh user.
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
	userIDs, err := scanIDs(rows)
	if err != nil {
		t.Fatalf("scan user ids: %v", err)
	}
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

type idRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}

func scanIDs(rows idRows) ([]int64, error) {
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func summaryIDs(summaries []campaign.Summary) []int64 {
	ids := make([]int64, 0, len(summaries))
	for _, summary := range summaries {
		ids = append(ids, summary.ID)
	}
	return ids
}

func listRecent(t *testing.T, pool *pgxpool.Pool) []campaign.Summary {
	t.Helper()
	summaries, err := campaign.ListRecent(context.Background(), pool)
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	return summaries
}

func TestRecentLimitIsTwenty(t *testing.T) {
	if campaign.RecentLimit != 20 {
		t.Fatalf("RecentLimit = %d, want 20", campaign.RecentLimit)
	}
}

func TestListRecentEmptyTableReturnsEmptyNonNilSlice(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	summaries, err := campaign.ListRecent(context.Background(), pool)
	if err != nil {
		t.Fatalf("ListRecent: %v", err)
	}
	if summaries == nil {
		t.Fatal("summaries is nil, want an empty non-nil slice")
	}
	if len(summaries) != 0 {
		t.Fatalf("len = %d, want 0", len(summaries))
	}
}

func TestListRecentOrdersNewestCreatedAtFirstNotByID(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	first := createDraft(t, pool)
	second := createDraft(t, pool)
	third := createDraft(t, pool)
	base := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	recentSetCreatedAt(t, pool, first.ID, base.Add(2*time.Hour))
	recentSetCreatedAt(t, pool, second.ID, base)
	recentSetCreatedAt(t, pool, third.ID, base.Add(time.Hour))

	got := summaryIDs(listRecent(t, pool))
	want := []int64{first.ID, third.ID, second.ID}
	if !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
}

func TestListRecentEqualCreatedAtOrdersHigherIDFirst(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	older := createDraft(t, pool)
	lowID := createDraft(t, pool)
	highID := createDraft(t, pool)
	same := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	recentSetCreatedAt(t, pool, older.ID, same.Add(-time.Hour))
	recentSetCreatedAt(t, pool, lowID.ID, same)
	recentSetCreatedAt(t, pool, highID.ID, same)

	got := summaryIDs(listRecent(t, pool))
	want := []int64{highID.ID, lowID.ID, older.ID}
	if !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
}

func TestListRecentKeepsAtMostRecentLimitNewest(t *testing.T) {
	tests := []struct {
		name      string
		total     int
		wantCount int
	}{
		{name: "one below the limit", total: campaign.RecentLimit - 1, wantCount: campaign.RecentLimit - 1},
		{name: "exactly the limit", total: campaign.RecentLimit, wantCount: campaign.RecentLimit},
		{name: "one above the limit", total: campaign.RecentLimit + 1, wantCount: campaign.RecentLimit},
		{name: "well above the limit", total: campaign.RecentLimit + 7, wantCount: campaign.RecentLimit},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			// Lower ids are newer, so keeping the highest ids would be wrong.
			rows, err := pool.Query(context.Background(),
				`INSERT INTO campaigns (brief, created_at)
				 SELECT 'brief ' || n, timestamptz '2025-05-01 12:00:00+00' - n * interval '1 minute'
				 FROM generate_series(1, $1::int) n
				 RETURNING id`, test.total)
			if err != nil {
				t.Fatalf("insert campaigns: %v", err)
			}
			inserted, err := scanIDs(rows)
			if err != nil {
				t.Fatalf("scan ids: %v", err)
			}
			slices.Sort(inserted)
			want := inserted[:test.wantCount]

			got := summaryIDs(listRecent(t, pool))
			if !slices.Equal(got, want) {
				t.Fatalf("ids = %v, want %v", got, want)
			}
		})
	}
}

func TestListRecentDeliveryIsNilBeforeApproval(t *testing.T) {
	for _, status := range []string{"draft", "audience_ready", "content_ready"} {
		t.Run(status, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			created := createDraft(t, pool)
			recentSetStatus(t, pool, created.ID, status)

			summaries := listRecent(t, pool)
			if len(summaries) != 1 {
				t.Fatalf("len = %d, want 1", len(summaries))
			}
			if string(summaries[0].Status) != status {
				t.Errorf("Status = %q, want %q", summaries[0].Status, status)
			}
			if summaries[0].Delivery != nil {
				t.Errorf("Delivery = %+v, want nil", *summaries[0].Delivery)
			}
		})
	}
}

func TestListRecentDeliveryIsPresentAfterApproval(t *testing.T) {
	for _, status := range []string{"sending", "completed", "failed"} {
		t.Run(status+" with no messages", func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			created := createDraft(t, pool)
			recentSetStatus(t, pool, created.ID, status)

			summaries := listRecent(t, pool)
			if len(summaries) != 1 {
				t.Fatalf("len = %d, want 1", len(summaries))
			}
			if summaries[0].Delivery == nil {
				t.Fatal("Delivery is nil, want zero counts")
			}
			if got := *summaries[0].Delivery; got != (campaign.Delivery{}) {
				t.Errorf("Delivery = %+v, want all zeros", got)
			}
		})
		t.Run(status+" with messages", func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			created := createDraft(t, pool)
			recentSetStatus(t, pool, created.ID, status)
			recentAddMessages(t, pool, created.ID, "sms", "sent", 2)

			summaries := listRecent(t, pool)
			if len(summaries) != 1 || summaries[0].Delivery == nil {
				t.Fatalf("summaries = %+v, want one with Delivery", summaries)
			}
			want := campaign.ChannelCounts{Total: 2, Sent: 2}
			if got := summaries[0].Delivery.SMS; got != want {
				t.Errorf("SMS = %+v, want %+v", got, want)
			}
		})
	}
}

func TestListRecentCountsMessagesPerChannelAndPerCampaign(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	first := createDraft(t, pool)
	second := createDraft(t, pool)
	third := createDraft(t, pool)
	recentSetStatus(t, pool, first.ID, "sending")
	recentSetStatus(t, pool, second.ID, "completed")
	recentSetStatus(t, pool, third.ID, "failed")

	recentAddMessages(t, pool, first.ID, "sms", "queued", 2)
	recentAddMessages(t, pool, first.ID, "sms", "sending", 1)
	recentAddMessages(t, pool, first.ID, "sms", "sent", 3)
	recentAddMessages(t, pool, first.ID, "sms", "failed", 1)

	recentAddMessages(t, pool, second.ID, "email", "queued", 1)
	recentAddMessages(t, pool, second.ID, "email", "sent", 4)
	recentAddMessages(t, pool, second.ID, "email", "failed", 2)
	recentAddMessages(t, pool, second.ID, "sms", "sent", 5)

	recentAddMessages(t, pool, third.ID, "email", "sending", 2)

	byID := map[int64]campaign.Summary{}
	for _, summary := range listRecent(t, pool) {
		byID[summary.ID] = summary
	}
	if len(byID) != 3 {
		t.Fatalf("got %d summaries, want 3", len(byID))
	}

	want := map[int64]campaign.Delivery{
		first.ID: {
			SMS:   campaign.ChannelCounts{Total: 7, Queued: 3, Sent: 3, Failed: 1},
			Email: campaign.ChannelCounts{},
		},
		second.ID: {
			SMS:   campaign.ChannelCounts{Total: 5, Sent: 5},
			Email: campaign.ChannelCounts{Total: 7, Queued: 1, Sent: 4, Failed: 2},
		},
		third.ID: {
			SMS:   campaign.ChannelCounts{},
			Email: campaign.ChannelCounts{Total: 2, Queued: 2},
		},
	}
	for id, wantDelivery := range want {
		got := byID[id].Delivery
		if got == nil {
			t.Errorf("campaign %d: Delivery is nil", id)
			continue
		}
		if *got != wantDelivery {
			t.Errorf("campaign %d: Delivery = %+v, want %+v", id, *got, wantDelivery)
		}
	}
}

func TestListRecentReturnsCreatedAtAndFullBriefUnchanged(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	brief := strings.Repeat("şğüöçı ", 100) + "\n\n  son\t"
	createdAt := time.Date(2025, 3, 4, 5, 6, 7, 123456000, time.UTC)
	var id int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO campaigns (brief, created_at) VALUES ($1, $2) RETURNING id`,
		brief, createdAt).Scan(&id); err != nil {
		t.Fatalf("insert campaign: %v", err)
	}

	summaries := listRecent(t, pool)
	if len(summaries) != 1 {
		t.Fatalf("len = %d, want 1", len(summaries))
	}
	got := summaries[0]
	if got.ID != id {
		t.Errorf("ID = %d, want %d", got.ID, id)
	}
	if got.Brief != brief {
		t.Errorf("Brief = %q, want the stored brief unchanged (%d runes)", got.Brief, len([]rune(brief)))
	}
	if !got.CreatedAt.Equal(createdAt) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, createdAt)
	}
}
