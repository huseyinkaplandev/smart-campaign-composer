package segment

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/store/storetest"
)

func takeSnapshot(t *testing.T, pool *pgxpool.Pool, input string) ([]Recipient, error) {
	t.Helper()
	rule, ruleErrors := Parse([]byte(input))
	if len(ruleErrors) > 0 {
		t.Fatalf("parse %s: %+v", input, ruleErrors)
	}
	var recipients []Recipient
	err := pgx.BeginFunc(context.Background(), pool, func(tx pgx.Tx) error {
		var err error
		recipients, err = Snapshot(context.Background(), tx, rule)
		return err
	})
	return recipients, err
}

func TestSnapshotEqualsTheCounts(t *testing.T) {
	pool := seededPool(t)
	for _, input := range []string{
		`{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`,
		`{"any": [{"attribute": "city", "op": "eq", "value": "Ankara"}, {"attribute": "city", "op": "eq", "value": "İzmir"}]}`,
		`{"all": [{"attribute": "city", "op": "neq", "value": "Ankara"}]}`,
		`{"all": [{"event": "add_to_cart", "op": "occurred", "within_days": 30}]}`,
	} {
		rule, _ := Parse([]byte(input))
		counts, err := Count(context.Background(), pool, rule)
		if err != nil {
			t.Fatalf("Count: %v", err)
		}
		recipients, err := takeSnapshot(t, pool, input)
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		var sms, email int64
		for _, recipient := range recipients {
			if recipient.Phone != "" {
				sms++
			}
			if recipient.Email != "" {
				email++
			}
			if recipient.Phone == "" && recipient.Email == "" {
				t.Errorf("recipient %d is reached on no channel", recipient.UserID)
			}
			if recipient.FirstName == "" || recipient.City == "" {
				t.Errorf("recipient = %+v, want the values of the variables", recipient)
			}
		}
		if sms != counts.SMSEligible || email != counts.EmailEligible || sms == 0 || email == 0 {
			t.Errorf("%s: snapshot = %d SMS, %d email; want %+v", input, sms, email, counts)
		}
	}
}

func TestSnapshotOfNoUsersIsEmpty(t *testing.T) {
	recipients, err := takeSnapshot(t, storetest.NewDB(t).Pool, `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`)
	if err != nil || len(recipients) != 0 {
		t.Fatalf("Snapshot = %+v, %v; want none", recipients, err)
	}
}

func TestSnapshotRejectsAnUnknownCity(t *testing.T) {
	_, err := takeSnapshot(t, seededPool(t), `{"all": [{"attribute": "city", "op": "neq", "value": "Atlantis"}]}`)
	if !errors.Is(err, ErrUnknownCity) {
		t.Fatalf("Snapshot = %v, want ErrUnknownCity", err)
	}
}
