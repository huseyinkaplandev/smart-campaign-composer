package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func sampleContent(marker string) content.Content {
	return content.Content{
		SMS:   content.SMS{Body: "Merhaba {{first_name}} " + marker},
		Email: content.Email{Subject: "Konu " + marker, Preheader: "Ön başlık " + marker, Body: "Gövde\n" + marker},
	}
}

func createAudienceReady(t *testing.T, pool *pgxpool.Pool) campaign.Campaign {
	t.Helper()
	created := createDraft(t, pool)
	saveSampleSegment(t, pool, created.ID)
	return created
}

func saveSampleSegment(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	if err := campaign.SaveSegment(context.Background(), pool, id, campaign.Segment{
		Rule:                json.RawMessage(sampleRule),
		UnsupportedCriteria: []string{"kriter"},
		Counts:              segment.Counts{Matched: 111, SMSEligible: 77, EmailEligible: 55},
	}); err != nil {
		t.Fatalf("SaveSegment: %v", err)
	}
}

func detail(t *testing.T, pool *pgxpool.Pool, id int64) campaign.Detail {
	t.Helper()
	found, err := campaign.GetDetail(context.Background(), pool, id)
	if err != nil {
		t.Fatalf("GetDetail: %v", err)
	}
	return found
}

func TestCanGenerateContentNeedsAnAudience(t *testing.T) {
	for status, want := range map[campaign.Status]bool{
		campaign.StatusDraft: false, campaign.StatusAudienceReady: true, campaign.StatusContentReady: true,
		"": false, "sending": false, "completed": false, "failed": false, "CONTENT_READY": false,
	} {
		if got := campaign.CanGenerateContent(status); got != want {
			t.Errorf("CanGenerateContent(%q) = %v, want %v", status, got, want)
		}
	}
}

func TestSaveContentWritesAndReplaces(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	created := createAudienceReady(t, pool)
	for _, marker := range []string{"bir", "iki"} {
		if err := campaign.SaveContent(context.Background(), pool, created.ID, sampleContent(marker)); err != nil {
			t.Fatalf("SaveContent(%s): %v", marker, err)
		}
		got := detail(t, pool, created.ID)
		if got.Status != campaign.StatusContentReady {
			t.Fatalf("status = %q, want content_ready", got.Status)
		}
		if got.Content == nil || *got.Content != sampleContent(marker) {
			t.Fatalf("content = %+v, want %+v", got.Content, sampleContent(marker))
		}
		if !int64Is(got.Matched, 111) || !reflect.DeepEqual(got.UnsupportedCriteria, []string{"kriter"}) {
			t.Fatalf("segment changed: %+v", got)
		}
	}
}

func TestSaveContentRefusesAndChangesNothing(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	draft := createDraft(t, pool)
	ready := createAudienceReady(t, pool)
	withContent := createAudienceReady(t, pool)
	if err := campaign.SaveContent(context.Background(), pool, withContent.ID, sampleContent("eski")); err != nil {
		t.Fatalf("SaveContent: %v", err)
	}
	invalid := sampleContent("x")
	invalid.Email.Subject = " "
	linked := sampleContent("https://evil.example.com")
	tests := []struct {
		name    string
		id      int64
		content content.Content
		want    error
	}{
		{"draft", draft.ID, sampleContent("x"), campaign.ErrConflict},
		{"audience_ready with an empty subject", ready.ID, invalid, campaign.ErrInvalidContent},
		{"content_ready with a link the brief does not hold", withContent.ID, linked, campaign.ErrInvalidContent},
		{"missing", withContent.ID + 1000, sampleContent("x"), campaign.ErrNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before, beforeError := campaign.GetDetail(context.Background(), pool, test.id)
			err := campaign.SaveContent(context.Background(), pool, test.id, test.content)
			if !errors.Is(err, test.want) {
				t.Fatalf("SaveContent error = %v, want %v", err, test.want)
			}
			after, afterError := campaign.GetDetail(context.Background(), pool, test.id)
			if !reflect.DeepEqual(after, before) || !errors.Is(afterError, beforeError) {
				t.Fatalf("campaign changed: before %+v, after %+v", before, after)
			}
		})
	}
}

func TestSaveSegmentDeletesTheContent(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	other := createAudienceReady(t, pool)
	created := createAudienceReady(t, pool)
	for _, id := range []int64{other.ID, created.ID} {
		if err := campaign.SaveContent(context.Background(), pool, id, sampleContent("x")); err != nil {
			t.Fatalf("SaveContent: %v", err)
		}
	}
	saveSampleSegment(t, pool, created.ID)

	got := detail(t, pool, created.ID)
	if got.Status != campaign.StatusAudienceReady || got.Content != nil {
		t.Fatalf("detail = %+v, want audience_ready without content", got)
	}
	if kept := detail(t, pool, other.ID); kept.Status != campaign.StatusContentReady || kept.Content == nil {
		t.Fatalf("the other campaign changed: %+v", kept)
	}
}

func TestFailedWritesKeepStatusAndContentTogether(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	ctx := context.Background()
	created := createAudienceReady(t, pool)
	if err := campaign.SaveContent(ctx, pool, created.ID, sampleContent("eski")); err != nil {
		t.Fatalf("SaveContent: %v", err)
	}
	audienceOnly := createAudienceReady(t, pool)
	for _, statement := range []string{
		`CREATE FUNCTION reject_status_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status IS DISTINCT FROM OLD.status THEN RAISE EXCEPTION 'rejected by the test'; END IF;
  RETURN NEW;
END $$`,
		`CREATE TRIGGER reject_status_change BEFORE UPDATE ON campaigns FOR EACH ROW EXECUTE FUNCTION reject_status_change()`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	var pgError *pgconn.PgError
	err := campaign.SaveSegment(ctx, pool, created.ID, campaign.Segment{Rule: json.RawMessage(otherRule)})
	if !errors.As(err, &pgError) {
		t.Fatalf("SaveSegment error = %v, want the trigger's", err)
	}
	if got := detail(t, pool, created.ID); got.Content == nil || got.Status != campaign.StatusContentReady {
		t.Fatalf("a failed segment write deleted the content: %+v", got)
	}
	if err := campaign.SaveContent(ctx, pool, audienceOnly.ID, sampleContent("yeni")); !errors.As(err, &pgError) {
		t.Fatalf("SaveContent error = %v, want the trigger's", err)
	}
	if got := detail(t, pool, audienceOnly.ID); got.Content != nil || got.Status != campaign.StatusAudienceReady {
		t.Fatalf("a failed content write left content behind: %+v", got)
	}
}

func TestGetDetailOfADraftHasNoSegmentAndNoContent(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	created := createDraft(t, pool)
	want := campaign.Detail{Campaign: created, UnsupportedCriteria: []string{}}
	if got := detail(t, pool, created.ID); !reflect.DeepEqual(got, want) {
		t.Fatalf("detail = %+v, want %+v", got, want)
	}
}

func TestGetDetailOfAMissingCampaignIsNotFound(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	if _, err := campaign.GetDetail(context.Background(), pool, 1); !errors.Is(err, campaign.ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}
