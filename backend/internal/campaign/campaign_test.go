package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/store/storetest"
)

const (
	checkViolation = "23514"

	sampleRule = `{"all": [
  {"attribute": "city", "op": "eq", "value": "İstanbul"},
  {"event": "add_to_cart", "op": "occurred_without_later", "later_event": "purchase", "within_days": 30}
]}`

	otherRule = `{"any": [{"attribute": "city", "op": "in", "values": ["Ankara", "İzmir"]}]}`

	turkishBrief = "İstanbul'daki kullanıcılar,\n  son 30 günde sepete ürün ekleyip\talışveriş yapmayanlar.\nşğüöçı İŞĞÜÖÇ"
)

// row is a campaign row as the tests compare it: JSON columns as text, every
// nullable column as a pointer.
type row struct {
	Status    string
	Rule      *string
	Criteria  *string
	Matched   *int64
	SMS       *int64
	Email     *int64
	UpdatedAt string
}

func readRow(t *testing.T, pool *pgxpool.Pool, id int64) row {
	t.Helper()
	var current row
	err := pool.QueryRow(context.Background(),
		`SELECT status, segment_rule::text, unsupported_criteria::text, matched_count,
		        sms_eligible_count, email_eligible_count, updated_at::text
		 FROM campaigns WHERE id = $1`, id).
		Scan(&current.Status, &current.Rule, &current.Criteria, &current.Matched,
			&current.SMS, &current.Email, &current.UpdatedAt)
	if err != nil {
		t.Fatalf("read campaign %d: %v", id, err)
	}
	return current
}

func readUpdatedAt(t *testing.T, pool *pgxpool.Pool, id int64) time.Time {
	t.Helper()
	var updatedAt time.Time
	if err := pool.QueryRow(context.Background(),
		`SELECT updated_at FROM campaigns WHERE id = $1`, id).Scan(&updatedAt); err != nil {
		t.Fatalf("read updated_at of campaign %d: %v", id, err)
	}
	return updatedAt
}

func jsonTextEqual(t *testing.T, got *string, want string) bool {
	t.Helper()
	if got == nil {
		return false
	}
	var gotValue, wantValue any
	if err := json.Unmarshal([]byte(*got), &gotValue); err != nil {
		t.Fatalf("stored JSON %q is invalid: %v", *got, err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("expected JSON %q is invalid: %v", want, err)
	}
	return reflect.DeepEqual(gotValue, wantValue)
}

func int64Is(got *int64, want int64) bool {
	return got != nil && *got == want
}

func createDraft(t *testing.T, pool *pgxpool.Pool) campaign.Campaign {
	t.Helper()
	created, err := campaign.Create(context.Background(), pool, "Ankara'daki kullanıcılar")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID <= 0 {
		t.Fatalf("Create returned id %d, want > 0", created.ID)
	}
	return created
}

func TestCreateReturnsDraftCampaignWithPositiveID(t *testing.T) {
	database := storetest.NewDB(t)

	first, err := campaign.Create(context.Background(), database.Pool, turkishBrief)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if first.ID <= 0 || first.Status != campaign.StatusDraft {
		t.Fatalf("Create = %+v, want id > 0 and status draft", first)
	}
	if first.Brief != turkishBrief {
		t.Fatalf("Create returned brief %q, want %q", first.Brief, turkishBrief)
	}

	second := createDraft(t, database.Pool)
	if second.ID == first.ID {
		t.Fatalf("two campaigns share id %d", first.ID)
	}
}

func TestGetReturnsTheStoredCampaign(t *testing.T) {
	database := storetest.NewDB(t)
	created, err := campaign.Create(context.Background(), database.Pool, turkishBrief)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := campaign.Get(context.Background(), database.Pool, created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	want := campaign.Campaign{ID: created.ID, Brief: turkishBrief, Status: campaign.StatusDraft}
	if got != want {
		t.Fatalf("Get = %+v, want %+v", got, want)
	}
}

func TestGetMissingCampaignIsNotFound(t *testing.T) {
	database := storetest.NewDB(t)
	created := createDraft(t, database.Pool)

	for _, id := range []int64{created.ID + 1000, 0, -1} {
		if _, err := campaign.Get(context.Background(), database.Pool, id); !errors.Is(err, campaign.ErrNotFound) {
			t.Fatalf("Get(%d) error = %v, want ErrNotFound", id, err)
		}
	}
}

func TestCreateRejectsBlankBriefWithTheDatabaseCheck(t *testing.T) {
	database := storetest.NewDB(t)
	createDraft(t, database.Pool)

	for _, brief := range []string{"", "   ", " \n\t ", "\n"} {
		_, err := campaign.Create(context.Background(), database.Pool, brief)
		var pgError *pgconn.PgError
		if !errors.As(err, &pgError) || pgError.Code != checkViolation {
			t.Fatalf("Create(%q) error = %v, want a check violation (SQLSTATE %s)", brief, err, checkViolation)
		}
	}

	var count int
	if err := database.Pool.QueryRow(context.Background(), `SELECT count(*) FROM campaigns`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("campaigns = %d, want only the first valid one", count)
	}
}

func TestSchemaAcceptsOnlyTheStatusesOfTheStateMachine(t *testing.T) {
	database := storetest.NewDB(t)
	ctx := context.Background()

	var defaultStatus string
	if err := database.Pool.QueryRow(ctx,
		`INSERT INTO campaigns (brief) VALUES ('x') RETURNING status`).Scan(&defaultStatus); err != nil {
		t.Fatalf("insert with default status: %v", err)
	}
	if defaultStatus != "draft" {
		t.Fatalf("default status = %q, want draft", defaultStatus)
	}

	for _, status := range []string{"draft", "audience_ready", "content_ready", "sending", "completed", "failed"} {
		if _, err := database.Pool.Exec(ctx, `INSERT INTO campaigns (brief, status) VALUES ('x', $1)`, status); err != nil {
			t.Fatalf("insert with status %q: %v", status, err)
		}
	}
	for _, status := range []string{"cancelled", "queued", "approved", "DRAFT", ""} {
		_, err := database.Pool.Exec(ctx, `INSERT INTO campaigns (brief, status) VALUES ('x', $1)`, status)
		var pgError *pgconn.PgError
		if !errors.As(err, &pgError) || pgError.Code != checkViolation {
			t.Fatalf("insert with status %q error = %v, want a check violation", status, err)
		}
	}
}

func TestCanGenerateSegmentAllowsEveryStatusBeforeApproval(t *testing.T) {
	tests := []struct {
		status campaign.Status
		want   bool
	}{
		{campaign.StatusDraft, true},
		{campaign.StatusAudienceReady, true},
		{"", false},
		{campaign.StatusContentReady, true},
		{"sending", false},
		{"completed", false},
		{"failed", false},
		{"cancelled", false},
		{"DRAFT", false},
	}
	for _, test := range tests {
		t.Run(string(test.status), func(t *testing.T) {
			if got := campaign.CanGenerateSegment(test.status); got != test.want {
				t.Fatalf("CanGenerateSegment(%q) = %v, want %v", test.status, got, test.want)
			}
		})
	}
}

func TestSaveSegmentOnDraftWritesRuleCriteriaCountsAndStatus(t *testing.T) {
	database := storetest.NewDB(t)
	created := createDraft(t, database.Pool)

	err := campaign.SaveSegment(context.Background(), database.Pool, created.ID, campaign.Segment{
		Rule:                json.RawMessage(sampleRule),
		UnsupportedCriteria: []string{"kargosu ücretsiz olanlar", "b"},
		Counts:              segment.Counts{Matched: 111, SMSEligible: 77, EmailEligible: 55},
	})
	if err != nil {
		t.Fatalf("SaveSegment: %v", err)
	}

	got := readRow(t, database.Pool, created.ID)
	if got.Status != string(campaign.StatusAudienceReady) {
		t.Errorf("status = %q, want audience_ready", got.Status)
	}
	if !jsonTextEqual(t, got.Rule, sampleRule) {
		t.Errorf("segment_rule = %v, want JSON equal to %s", got.Rule, sampleRule)
	}
	if !jsonTextEqual(t, got.Criteria, `["kargosu ücretsiz olanlar", "b"]`) {
		t.Errorf("unsupported_criteria = %v, want the two criteria in order", got.Criteria)
	}
	if !int64Is(got.Matched, 111) || !int64Is(got.SMS, 77) || !int64Is(got.Email, 55) {
		t.Errorf("counts (matched, sms, email) = (%v, %v, %v), want (111, 77, 55)", got.Matched, got.SMS, got.Email)
	}
}

func TestSaveSegmentStoresEmptyCriteriaAsEmptyArray(t *testing.T) {
	for name, criteria := range map[string][]string{"empty slice": {}, "nil slice": nil} {
		t.Run(name, func(t *testing.T) {
			database := storetest.NewDB(t)
			created := createDraft(t, database.Pool)

			err := campaign.SaveSegment(context.Background(), database.Pool, created.ID, campaign.Segment{
				Rule:                json.RawMessage(sampleRule),
				UnsupportedCriteria: criteria,
				Counts:              segment.Counts{Matched: 3, SMSEligible: 2, EmailEligible: 1},
			})
			if err != nil {
				t.Fatalf("SaveSegment: %v", err)
			}
			got := readRow(t, database.Pool, created.ID)
			if got.Criteria == nil || !jsonTextEqual(t, got.Criteria, `[]`) {
				t.Fatalf("unsupported_criteria = %v, want the JSON array [] and not NULL or null", got.Criteria)
			}
		})
	}
}

func TestSaveSegmentOnAudienceReadyReplacesEverything(t *testing.T) {
	database := storetest.NewDB(t)
	created := createDraft(t, database.Pool)
	ctx := context.Background()

	if err := campaign.SaveSegment(ctx, database.Pool, created.ID, campaign.Segment{
		Rule:                json.RawMessage(sampleRule),
		UnsupportedCriteria: []string{"eski kriter"},
		Counts:              segment.Counts{Matched: 111, SMSEligible: 77, EmailEligible: 55},
	}); err != nil {
		t.Fatalf("first SaveSegment: %v", err)
	}
	before := readUpdatedAt(t, database.Pool, created.ID)

	if err := campaign.SaveSegment(ctx, database.Pool, created.ID, campaign.Segment{
		Rule:                json.RawMessage(otherRule),
		UnsupportedCriteria: []string{},
		Counts:              segment.Counts{Matched: 40, SMSEligible: 30, EmailEligible: 20},
	}); err != nil {
		t.Fatalf("second SaveSegment on an audience_ready campaign: %v", err)
	}

	got := readRow(t, database.Pool, created.ID)
	if got.Status != string(campaign.StatusAudienceReady) {
		t.Errorf("status = %q, want audience_ready", got.Status)
	}
	if !jsonTextEqual(t, got.Rule, otherRule) {
		t.Errorf("segment_rule = %v, want the new rule %s", got.Rule, otherRule)
	}
	if !jsonTextEqual(t, got.Criteria, `[]`) {
		t.Errorf("unsupported_criteria = %v, want the old criteria replaced by []", got.Criteria)
	}
	if !int64Is(got.Matched, 40) || !int64Is(got.SMS, 30) || !int64Is(got.Email, 20) {
		t.Errorf("counts (matched, sms, email) = (%v, %v, %v), want (40, 30, 20)", got.Matched, got.SMS, got.Email)
	}
	if after := readUpdatedAt(t, database.Pool, created.ID); after.Before(before) {
		t.Errorf("updated_at went backwards: %v -> %v", before, after)
	}
}

func TestSaveSegmentOfMissingCampaignIsNotFound(t *testing.T) {
	database := storetest.NewDB(t)
	created := createDraft(t, database.Pool)

	err := campaign.SaveSegment(context.Background(), database.Pool, created.ID+1000, campaign.Segment{
		Rule:   json.RawMessage(sampleRule),
		Counts: segment.Counts{Matched: 1, SMSEligible: 1, EmailEligible: 1},
	})
	if !errors.Is(err, campaign.ErrNotFound) {
		t.Fatalf("SaveSegment error = %v, want ErrNotFound", err)
	}
	if got := readRow(t, database.Pool, created.ID); got.Status != "draft" || got.Rule != nil {
		t.Fatalf("an unrelated campaign changed: %+v", got)
	}
}

func TestSaveSegmentRejectsRulesThatParseRejectsAndChangesNothing(t *testing.T) {
	rules := map[string]string{
		"unknown attribute": `{"all": [{"attribute": "sms_opt_in", "op": "eq", "value": "true"}]}`,
		"days over limit":   `{"all": [{"event": "purchase", "op": "occurred", "within_days": 366}]}`,
		"not JSON":          `SELECT * FROM users`,
		"empty":             ``,
		"empty object":      `{}`,
		"empty group":       `{"all": []}`,
	}
	for _, state := range []string{"draft", "audience_ready"} {
		for name, rule := range rules {
			t.Run(state+"/"+name, func(t *testing.T) {
				database := storetest.NewDB(t)
				created := createDraft(t, database.Pool)
				if state == "audience_ready" {
					if err := campaign.SaveSegment(context.Background(), database.Pool, created.ID, campaign.Segment{
						Rule:                json.RawMessage(sampleRule),
						UnsupportedCriteria: []string{"eski kriter"},
						Counts:              segment.Counts{Matched: 111, SMSEligible: 77, EmailEligible: 55},
					}); err != nil {
						t.Fatalf("setup SaveSegment: %v", err)
					}
				}
				before := readRow(t, database.Pool, created.ID)

				err := campaign.SaveSegment(context.Background(), database.Pool, created.ID, campaign.Segment{
					Rule:                json.RawMessage(rule),
					UnsupportedCriteria: []string{"yeni kriter"},
					Counts:              segment.Counts{Matched: 9, SMSEligible: 8, EmailEligible: 7},
				})
				if !errors.Is(err, campaign.ErrInvalidRule) {
					t.Fatalf("SaveSegment error = %v, want ErrInvalidRule", err)
				}
				if after := readRow(t, database.Pool, created.ID); !reflect.DeepEqual(after, before) {
					t.Fatalf("row changed after a rejected rule: before %+v, after %+v", before, after)
				}
			})
		}
	}
}

func TestSaveSegmentKeepsNothingWhenTheWriteFailsInTheMiddle(t *testing.T) {
	const rejectStatusChange = `
CREATE FUNCTION reject_status_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status IS DISTINCT FROM OLD.status THEN
    RAISE EXCEPTION 'status change rejected by the test';
  END IF;
  RETURN NEW;
END
$$`
	const attachTrigger = `CREATE TRIGGER reject_status_change BEFORE UPDATE ON campaigns
FOR EACH ROW EXECUTE FUNCTION reject_status_change()`
	const rejectEmailCount = `ALTER TABLE campaigns ADD CONSTRAINT reject_email_count
CHECK (email_eligible_count IS NULL OR email_eligible_count <> 424242)`

	tests := []struct {
		name          string
		state         string
		statements    []string
		failingCounts segment.Counts
	}{
		{
			name:          "draft, status change rejected after the data columns",
			state:         "draft",
			statements:    []string{rejectStatusChange, attachTrigger},
			failingCounts: segment.Counts{Matched: 5, SMSEligible: 4, EmailEligible: 3},
		},
		{
			name:          "draft, count column rejected",
			state:         "draft",
			statements:    []string{rejectEmailCount},
			failingCounts: segment.Counts{Matched: 5, SMSEligible: 4, EmailEligible: 424242},
		},
		{
			name:          "audience_ready, count column rejected",
			state:         "audience_ready",
			statements:    []string{rejectEmailCount},
			failingCounts: segment.Counts{Matched: 5, SMSEligible: 4, EmailEligible: 424242},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			database := storetest.NewDB(t)
			created := createDraft(t, database.Pool)
			if test.state == "audience_ready" {
				if err := campaign.SaveSegment(ctx, database.Pool, created.ID, campaign.Segment{
					Rule:                json.RawMessage(sampleRule),
					UnsupportedCriteria: []string{"eski kriter"},
					Counts:              segment.Counts{Matched: 111, SMSEligible: 77, EmailEligible: 55},
				}); err != nil {
					t.Fatalf("setup SaveSegment: %v", err)
				}
			}
			for _, statement := range test.statements {
				if _, err := database.Pool.Exec(ctx, statement); err != nil {
					t.Fatalf("setup statement: %v", err)
				}
			}
			before := readRow(t, database.Pool, created.ID)

			err := campaign.SaveSegment(ctx, database.Pool, created.ID, campaign.Segment{
				Rule:                json.RawMessage(otherRule),
				UnsupportedCriteria: []string{"yeni kriter"},
				Counts:              test.failingCounts,
			})
			var pgError *pgconn.PgError
			if !errors.As(err, &pgError) {
				t.Fatalf("SaveSegment error = %v, want the database error", err)
			}
			if after := readRow(t, database.Pool, created.ID); !reflect.DeepEqual(after, before) {
				t.Fatalf("a failed write left changes: before %+v, after %+v", before, after)
			}
		})
	}
}
