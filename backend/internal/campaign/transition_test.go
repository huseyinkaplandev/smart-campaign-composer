package campaign_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/store/storetest"
)

// transition runs campaign.Transition in its own transaction, commits it when
// it succeeds and rolls it back otherwise.
func transition(t *testing.T, pool *pgxpool.Pool, id int64, from, to campaign.Status) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := campaign.Transition(ctx, tx, id, from, to); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return nil
}

func TestTransitionMovesTheCampaignOnlyFromTheExpectedStatus(t *testing.T) {
	tests := []struct {
		name         string
		startStatus  campaign.Status
		from, to     campaign.Status
		wantConflict bool
		wantStatus   campaign.Status
	}{
		{
			name:        "matching from changes the status",
			startStatus: campaign.StatusDraft,
			from:        campaign.StatusDraft, to: campaign.StatusAudienceReady,
			wantStatus: campaign.StatusAudienceReady,
		},
		{
			name:        "audience_ready to audience_ready is a valid transition",
			startStatus: campaign.StatusAudienceReady,
			from:        campaign.StatusAudienceReady, to: campaign.StatusAudienceReady,
			wantStatus: campaign.StatusAudienceReady,
		},
		{
			name:        "wrong from on a draft",
			startStatus: campaign.StatusDraft,
			from:        campaign.StatusAudienceReady, to: campaign.StatusDraft,
			wantConflict: true,
			wantStatus:   campaign.StatusDraft,
		},
		{
			name:        "wrong from on an audience_ready campaign",
			startStatus: campaign.StatusAudienceReady,
			from:        campaign.StatusDraft, to: campaign.StatusAudienceReady,
			wantConflict: true,
			wantStatus:   campaign.StatusAudienceReady,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := storetest.NewDB(t)
			created := createDraft(t, database.Pool)
			if test.startStatus == campaign.StatusAudienceReady {
				if _, err := database.Pool.Exec(context.Background(),
					`UPDATE campaigns SET status = 'audience_ready' WHERE id = $1`, created.ID); err != nil {
					t.Fatalf("setup status: %v", err)
				}
			}
			before := readUpdatedAt(t, database.Pool, created.ID)

			err := transition(t, database.Pool, created.ID, test.from, test.to)
			if test.wantConflict {
				if !errors.Is(err, campaign.ErrConflict) {
					t.Fatalf("Transition error = %v, want ErrConflict", err)
				}
			} else if err != nil {
				t.Fatalf("Transition: %v", err)
			}

			got, err := campaign.Get(context.Background(), database.Pool, created.ID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if got.Status != test.wantStatus {
				t.Fatalf("status = %q, want %q", got.Status, test.wantStatus)
			}
			if after := readUpdatedAt(t, database.Pool, created.ID); after.Before(before) {
				t.Fatalf("updated_at went backwards: %v -> %v", before, after)
			}
		})
	}
}

func TestTransitionOfMissingCampaignIsConflict(t *testing.T) {
	database := storetest.NewDB(t)
	created := createDraft(t, database.Pool)

	err := transition(t, database.Pool, created.ID+1000, campaign.StatusDraft, campaign.StatusAudienceReady)
	if !errors.Is(err, campaign.ErrConflict) {
		t.Fatalf("Transition error = %v, want ErrConflict", err)
	}
	if got := readRow(t, database.Pool, created.ID); got.Status != "draft" {
		t.Fatalf("an unrelated campaign changed: %+v", got)
	}
}
