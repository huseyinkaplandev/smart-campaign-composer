package delivery_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/delivery"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestClaimMarksTheRowsAndReturnsTheirText(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelEmail, 3)
	addMessages(t, pool, id, delivery.ChannelSMS, 1)

	claimed, err := delivery.Claim(context.Background(), pool, delivery.ChannelEmail, 2, time.Minute)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("Claim = %d messages, %v; want 2", len(claimed), err)
	}
	for _, message := range claimed {
		if message.Channel != delivery.ChannelEmail || message.Subject != "Konu" || message.Preheader != "Ön" ||
			message.Body != "Gövde" || message.Recipient == "" || message.Attempts != 0 {
			t.Errorf("message = %+v", message)
		}
		var matches bool
		if err := pool.QueryRow(context.Background(),
			`SELECT status = 'sending' AND claim_id = $2::uuid AND recipient = $3
			        AND locked_until BETWEEN now() + interval '50 seconds' AND now() + interval '60 seconds'
			 FROM messages WHERE id = $1::uuid`, message.ID, message.ClaimID, message.Recipient).Scan(&matches); err != nil || !matches {
			t.Errorf("row of %s holds the claim = %v (%v)", message.ID, matches, err)
		}
	}
	requireCounts(t, pool, id, map[string]int{"sending": 2, "queued": 2})
}

func TestClaimLeavesTheOtherChannelAndLaterRetriesAlone(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 2)
	mustExec(t, pool, `UPDATE messages SET next_attempt_at = now() + interval '1 minute' WHERE campaign_id = $1`, id)
	addMessages(t, pool, id, delivery.ChannelEmail, 2)
	claimed, err := delivery.Claim(context.Background(), pool, delivery.ChannelSMS, 10, time.Minute)
	if err != nil || len(claimed) != 0 {
		t.Fatalf("Claim = %+v, %v; want none", claimed, err)
	}
	requireCounts(t, pool, id, map[string]int{"queued": 4})
}

func TestConcurrentClaimsNeverShareARow(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	const messages = 400
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, messages)
	var mutex sync.Mutex
	owners := map[string]int{}
	start := make(chan struct{})
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			<-start
			for {
				claimed, err := delivery.Claim(context.Background(), pool, delivery.ChannelSMS, 10, time.Minute)
				if err != nil {
					t.Errorf("Claim: %v", err)
					return
				}
				if len(claimed) == 0 {
					return
				}
				mutex.Lock()
				for _, message := range claimed {
					owners[message.ID]++
				}
				mutex.Unlock()
			}
		})
	}
	close(start)
	group.Wait()
	if len(owners) != messages {
		t.Errorf("claimed %d messages, want %d", len(owners), messages)
	}
	for message, count := range owners {
		if count != 1 {
			t.Errorf("message %s claimed %d times, want 1", message, count)
		}
	}
	requireCounts(t, pool, id, map[string]int{"sending": messages})
}

func TestRecoverExpiredReturnsOnlyExpiredRowsToTheQueue(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	expired := createCampaign(t, pool, "sending", delivery.ChannelSMS, 2)
	mustExec(t, pool, `UPDATE messages SET attempts = 2`)
	stick(t, pool, expired, "-1 second")
	held := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	stick(t, pool, held, "1 minute")
	finished := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	mustExec(t, pool, `UPDATE messages SET status = 'sent' WHERE campaign_id = $1`, finished)

	recovered, err := delivery.RecoverExpired(context.Background(), pool)
	if err != nil || recovered != 2 {
		t.Fatalf("RecoverExpired = %d, %v; want 2", recovered, err)
	}
	requireCounts(t, pool, expired, map[string]int{"queued": 2})
	requireCounts(t, pool, held, map[string]int{"sending": 1})
	requireCounts(t, pool, finished, map[string]int{"sent": 1})
	var kept int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM messages WHERE campaign_id = $1 AND attempts = 2 AND claim_id IS NULL AND locked_until IS NULL`,
		expired).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("recovered rows with their attempts and no claim = %d (%v), want 2", kept, err)
	}
}
