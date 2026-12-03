package campaign_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/store/storetest"
)

// Every combination of consent and address, against rules whose shape could
// widen the consent filter if it were joined without parentheses.
func TestSecurityGateApproveNeverBypassesConsent(t *testing.T) {
	for name, rule := range map[string]string{
		"all": ankaraRule,
		"any": `{"any": [{"attribute": "city", "op": "eq", "value": "Ankara"}, {"attribute": "city", "op": "eq", "value": "İzmir"}]}`,
		"neq": `{"all": [{"attribute": "city", "op": "neq", "value": "İzmir"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			addUser(t, pool, testUser{first: "A", last: "B", city: "İzmir"})
			want := map[string]bool{}
			for bits := range 16 {
				user := testUser{first: "A", last: "B", city: "Ankara",
					sms: bits&1 != 0, email: bits&2 != 0, noPhone: bits&4 != 0, noEmail: bits&8 != 0}
				id := addUser(t, pool, user)
				if user.sms && !user.noPhone {
					want[fmt.Sprintf("sms %d %s", id, phoneOf(id))] = true
				}
				if user.email && !user.noEmail {
					want[fmt.Sprintf("email %d %s", id, emailOf(id))] = true
				}
			}
			id := createContentReady(t, pool, rule, sampleContent("x"))
			if err := campaign.Approve(context.Background(), pool, id); err != nil {
				t.Fatalf("Approve: %v", err)
			}
			got := readMessages(t, pool, id)
			if len(got) != len(want) || len(want) != 8 {
				t.Errorf("messages = %d, want %d (8)", len(got), len(want))
			}
			for _, message := range got {
				if key := fmt.Sprintf("%s %d %s", message.Channel, message.UserID, message.Recipient); !want[key] {
					t.Errorf("message without consent: %s", key)
				}
			}
		})
	}
}

// The counts shown to the human are older than the approval; consent is read again.
func TestSecurityGateApproveReadsConsentAtApprovalTime(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	withdrawn := addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true, email: true})
	kept := addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true})
	id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
	mustExec(t, pool, `UPDATE users SET sms_opt_in = false, email_opt_in = false WHERE id = $1`, withdrawn)

	if err := campaign.Approve(context.Background(), pool, id); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	got := readMessages(t, pool, id)
	if len(got) != 1 || got[0].UserID != kept || got[0].Channel != "sms" {
		t.Fatalf("messages = %+v, want one SMS to user %d", got, kept)
	}
}

func TestSecurityGateOnlyContentReadyIsApproved(t *testing.T) {
	for _, status := range []string{"draft", "audience_ready", "sending", "completed", "failed"} {
		t.Run(status, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			addUser(t, pool, testUser{first: "A", last: "B", city: "Ankara", sms: true, email: true})
			id := createContentReady(t, pool, ankaraRule, sampleContent("x"))
			mustExec(t, pool, `UPDATE campaigns SET status = $2 WHERE id = $1`, id, status)

			if err := campaign.Approve(context.Background(), pool, id); !errors.Is(err, campaign.ErrConflict) {
				t.Fatalf("Approve = %v, want ErrConflict", err)
			}
			if got := readRow(t, pool, id).Status; got != status {
				t.Errorf("status = %q, want %q", got, status)
			}
			if got := readMessages(t, pool, id); len(got) != 0 {
				t.Errorf("messages = %+v, want none", got)
			}
		})
	}
}
