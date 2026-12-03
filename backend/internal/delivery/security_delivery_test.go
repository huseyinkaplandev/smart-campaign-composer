package delivery_test

import (
	"context"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/delivery"
	"smart-campaign-composer/backend/internal/store/storetest"
)

// Message rows of a campaign that nobody approved, for example written by hand,
// are never claimed, sent or recovered into a send.
func TestSecurityGateNothingIsSentWithoutApproval(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	statuses := []string{"draft", "audience_ready", "content_ready", "completed", "failed"}
	var unapproved []int64
	for _, status := range statuses {
		unapproved = append(unapproved, createCampaign(t, pool, status, delivery.ChannelSMS, 2))
		expired := createCampaign(t, pool, status, delivery.ChannelEmail, 1)
		stick(t, pool, expired, "-1 second")
		unapproved = append(unapproved, expired)
	}
	for _, channel := range []delivery.Channel{delivery.ChannelSMS, delivery.ChannelEmail} {
		claimed, err := delivery.Claim(context.Background(), pool, channel, 100, time.Minute)
		if err != nil || len(claimed) != 0 {
			t.Fatalf("Claim of unapproved campaigns = %d messages, %v; want none", len(claimed), err)
		}
	}

	provider := &recordingProvider{}
	startWorker(t, pool, provider, fastConfig())
	approved := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	waitForStatus(t, pool, approved, "completed")
	time.Sleep(100 * time.Millisecond)
	provider.requireCallsPerMessage(t, 1, 1)
	for index, id := range unapproved {
		if got := messageCounts(t, pool, id); got["sent"] != 0 || got["failed"] != 0 {
			t.Errorf("messages of a %s campaign = %v, want none sent", statuses[index/2], got)
		}
	}
}

// The second line of defense: the row keeps the limits of DECISIONS #10 and #11.
func TestSecurityGateMessageRowsKeepTheLimits(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "draft", delivery.ChannelSMS, 1)
	email := createCampaign(t, pool, "draft", delivery.ChannelEmail, 1)
	for name, change := range map[string]string{
		"long sms":          `UPDATE messages SET rendered_body = repeat('a', 161) WHERE channel = 'sms'`,
		"empty sms":         `UPDATE messages SET rendered_body = ' ' WHERE channel = 'sms'`,
		"long subject":      `UPDATE messages SET rendered_subject = repeat('a', 81) WHERE channel = 'email'`,
		"no subject":        `UPDATE messages SET rendered_subject = NULL WHERE channel = 'email'`,
		"subject in an sms": `UPDATE messages SET rendered_subject = 'x' WHERE channel = 'sms'`,
		"no recipient":      `UPDATE messages SET recipient = '' WHERE channel = 'sms'`,
		"unknown channel":   `UPDATE messages SET channel = 'push' WHERE channel = 'sms'`,
		"unknown status":    `UPDATE messages SET status = 'done'`,
		"claim lost":        `UPDATE messages SET status = 'sending'`,
		"claim kept":        `UPDATE messages SET status = 'sent', claim_id = gen_random_uuid(), locked_until = now()`,
	} {
		if _, err := pool.Exec(context.Background(), change); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	requireCounts(t, pool, id, map[string]int{"queued": 1})
	requireCounts(t, pool, email, map[string]int{"queued": 1})
}
