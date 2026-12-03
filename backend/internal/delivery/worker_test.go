package delivery_test

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/delivery"
	"smart-campaign-composer/backend/internal/mockprovider"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestWorkerSendsEveryMessageOnceAndCompletesTheCampaign(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 45)
	addMessages(t, pool, id, delivery.ChannelEmail, 30)
	provider := &recordingProvider{}
	startWorker(t, pool, provider, fastConfig())
	waitForStatus(t, pool, id, "completed")

	provider.requireCallsPerMessage(t, 75, 1)
	requireCounts(t, pool, id, map[string]int{"sent": 75})
	var recorded int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM messages WHERE attempts = 1 AND sent_at IS NOT NULL AND last_error IS NULL
		   AND claim_id IS NULL AND provider_message_id = 'provider-' || id`).Scan(&recorded); err != nil || recorded != 75 {
		t.Fatalf("rows with the recorded result = %d (%v), want 75", recorded, err)
	}
}

// The test DECISIONS and the D6 note name as the double-send test: it must go
// red without FOR UPDATE SKIP LOCKED in Claim.
func TestTwoWorkersSendEveryMessageOnce(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	const messages = 400
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, messages)
	provider := &recordingProvider{}
	startWorker(t, pool, provider, fastConfig())
	startWorker(t, pool, provider, fastConfig())
	waitForStatus(t, pool, id, "completed")
	provider.requireCallsPerMessage(t, messages, 1)
	requireCounts(t, pool, id, map[string]int{"sent": messages})
}

// A lost result means a second provider call after the lease, so a write that
// fails is tried again. A sequence counts the failures, because it survives the
// rollback of the failed statement.
func TestWorkerWritesAResultAgainAfterADatabaseError(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	mustExec(t, pool, `CREATE SEQUENCE failed_writes`)
	mustExec(t, pool, `CREATE FUNCTION fail_first_writes() RETURNS trigger LANGUAGE plpgsql AS $$
	    BEGIN
	        IF nextval('failed_writes') <= 3 THEN RAISE EXCEPTION 'database error'; END IF;
	        RETURN NEW;
	    END $$`)
	mustExec(t, pool, `CREATE TRIGGER fail_first_writes BEFORE UPDATE ON messages
	    FOR EACH ROW WHEN (NEW.status = 'sent') EXECUTE FUNCTION fail_first_writes()`)
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	provider := &recordingProvider{}
	config := fastConfig()
	config.Lease = 3 * time.Second
	startWorker(t, pool, provider, config)
	waitForStatus(t, pool, id, "completed")
	provider.requireCallsPerMessage(t, 1, 1)
}

// The provider must not be called while a transaction holds the rows.
func TestWorkerHoldsNoRowLockDuringTheProviderCall(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	provider := &recordingProvider{answer: func(ctx context.Context, message delivery.Message, _ int) error {
		var status string
		return pool.QueryRow(ctx, `SELECT status FROM messages WHERE id = $1::uuid FOR UPDATE NOWAIT`, message.ID).Scan(&status)
	}}
	startWorker(t, pool, provider, fastConfig())
	waitForStatus(t, pool, id, "completed")
	provider.requireCallsPerMessage(t, 1, 1)
}

func TestWorkerRetriesAFailedCall(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 5)
	provider := &recordingProvider{answer: func(_ context.Context, message delivery.Message, call int) error {
		if message.Attempts != call-1 {
			return delivery.ErrRejected
		}
		if call < 3 {
			return errUnavailable
		}
		return nil
	}}
	startWorker(t, pool, provider, fastConfig())
	waitForStatus(t, pool, id, "completed")
	provider.requireCallsPerMessage(t, 5, 3)
	requireCounts(t, pool, id, map[string]int{"sent": 5})
}

func TestWorkerGivesUpAfterMaxAttempts(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 4)
	provider := &recordingProvider{answer: func(context.Context, delivery.Message, int) error { return errUnavailable }}
	startWorker(t, pool, provider, fastConfig())
	waitForStatus(t, pool, id, "failed")
	provider.requireCallsPerMessage(t, 4, 3)
	requireCounts(t, pool, id, map[string]int{"failed": 4})
	var recorded int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM messages WHERE attempts = 3 AND last_error IS NOT NULL AND sent_at IS NULL`).Scan(&recorded); err != nil || recorded != 4 {
		t.Fatalf("rows with 3 attempts and an error = %d (%v), want 4", recorded, err)
	}
}

func TestWorkerSchedulesTheNextAttemptOnTheRow(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	config := fastConfig()
	config.Backoff = time.Minute
	provider := &recordingProvider{answer: func(context.Context, delivery.Message, int) error { return errUnavailable }}
	startWorker(t, pool, provider, config)
	waitFor(t, "a scheduled retry", func() bool {
		var scheduled bool
		err := pool.QueryRow(context.Background(),
			`SELECT status = 'queued' AND attempts = 1 AND last_error IS NOT NULL
			        AND next_attempt_at BETWEEN now() + interval '25 seconds' AND now() + interval '90 seconds'
			 FROM messages WHERE campaign_id = $1`, id).Scan(&scheduled)
		return err == nil && scheduled
	})
	time.Sleep(50 * time.Millisecond)
	provider.requireCallsPerMessage(t, 1, 1)
	if got := campaignStatus(t, pool, id); got != "sending" {
		t.Fatalf("status = %q, want sending while a retry waits", got)
	}
}

func TestWorkerFailsARejectedMessageAtOnce(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 2)
	var rejected atomic.Bool
	provider := &recordingProvider{answer: func(context.Context, delivery.Message, int) error {
		if rejected.CompareAndSwap(false, true) {
			return delivery.ErrRejected
		}
		return nil
	}}
	startWorker(t, pool, provider, fastConfig())
	waitForStatus(t, pool, id, "completed")
	provider.requireCallsPerMessage(t, 2, 1)
	requireCounts(t, pool, id, map[string]int{"sent": 1, "failed": 1})
}

// A throttled call pauses the channel and is not an attempt (CLAUDE.md invariant 6).
func TestWorkerPausesAThrottledChannel(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	const pause = 300 * time.Millisecond
	var first, second atomic.Int64
	provider := &recordingProvider{answer: func(_ context.Context, message delivery.Message, call int) error {
		if message.Attempts != 0 {
			return delivery.ErrRejected
		}
		if call == 1 {
			first.Store(time.Now().UnixNano())
			return &delivery.ThrottledError{RetryAfter: pause}
		}
		second.Store(time.Now().UnixNano())
		return nil
	}}
	startWorker(t, pool, provider, fastConfig())
	waitForStatus(t, pool, id, "completed")
	requireCounts(t, pool, id, map[string]int{"sent": 1})
	if waited := time.Duration(second.Load() - first.Load()); waited < pause {
		t.Fatalf("second call came after %s, want at least %s", waited, pause)
	}
}

func TestWorkerRecoversAStuckMessageAndSendsItOnce(t *testing.T) {
	for name, acceptedBefore := range map[string]bool{"died before the call": false, "died after the call": true} {
		t.Run(name, func(t *testing.T) {
			pool := storetest.NewDB(t).Pool
			provider := mockprovider.New(mockprovider.Config{}, slog.New(slog.DiscardHandler))
			server := httptest.NewServer(provider.Handler())
			t.Cleanup(server.Close)
			sender := delivery.NewHTTPProvider(server.URL)

			id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
			if acceptedBefore {
				claimed, err := delivery.Claim(context.Background(), pool, delivery.ChannelSMS, 1, time.Minute)
				if err != nil || len(claimed) != 1 {
					t.Fatalf("Claim = %+v, %v", claimed, err)
				}
				if _, err := sender.Send(context.Background(), claimed[0]); err != nil {
					t.Fatalf("Send: %v", err)
				}
			}
			stick(t, pool, id, "-1 second")

			startWorker(t, pool, sender, fastConfig())
			waitForStatus(t, pool, id, "completed")
			got := provider.Received()
			wantCalls := 1
			if acceptedBefore {
				wantCalls = 2
			}
			if len(got) != 1 || got[0].Calls != wantCalls {
				t.Fatalf("provider received = %+v, want one message after %d calls", got, wantCalls)
			}
			var matches bool
			if err := pool.QueryRow(context.Background(),
				`SELECT status = 'sent' AND provider_message_id = $1 AND id::text = $2 FROM messages`,
				got[0].MessageID, got[0].IdempotencyKey).Scan(&matches); err != nil || !matches {
				t.Fatalf("row holds the provider's answer = %v (%v)", matches, err)
			}
		})
	}
}

func TestWorkerLeavesAHeldMessageAlone(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	stick(t, pool, id, "1 minute")
	provider := &recordingProvider{}
	startWorker(t, pool, provider, fastConfig())
	other := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	waitForStatus(t, pool, other, "completed")
	provider.requireCallsPerMessage(t, 1, 1)
	requireCounts(t, pool, id, map[string]int{"sending": 1})
}

// A worker that comes back after its lease must not overwrite the new claim.
func TestALateResultDoesNotOverwriteANewClaim(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	answered := make(chan struct{})
	provider := &recordingProvider{answer: func(context.Context, delivery.Message, int) error {
		defer close(answered)
		stick(t, pool, id, "1 minute")
		return nil
	}}
	stop := startWorker(t, pool, provider, fastConfig())
	select {
	case <-answered:
	case <-time.After(10 * time.Second):
		t.Fatal("provider was not called")
	}
	stop()
	requireCounts(t, pool, id, map[string]int{"sending": 1})
}

func TestWorkerFinishesACampaignLeftByADeadProcess(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	sent := createCampaign(t, pool, "sending", delivery.ChannelSMS, 2)
	mustExec(t, pool, `UPDATE messages SET status = 'sent' WHERE campaign_id = $1`, sent)
	failed := createCampaign(t, pool, "sending", delivery.ChannelSMS, 2)
	mustExec(t, pool, `UPDATE messages SET status = 'failed' WHERE campaign_id = $1`, failed)
	config := fastConfig()
	config.MaintenanceInterval = time.Hour
	startWorker(t, pool, &recordingProvider{}, config)
	waitForStatus(t, pool, sent, "completed")
	waitForStatus(t, pool, failed, "failed")
}

func TestWorkerFinishesPeriodically(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	provider := &recordingProvider{}
	startWorker(t, pool, provider, fastConfig())
	warmUp := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	waitForStatus(t, pool, warmUp, "completed")
	late := createCampaign(t, pool, "content_ready", delivery.ChannelSMS, 1)
	mustExec(t, pool, `UPDATE messages SET status = 'sent' WHERE campaign_id = $1`, late)
	setStatus(t, pool, late, "sending")
	waitForStatus(t, pool, late, "completed")
}

func TestWorkerFinishesAfterABatch(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	config := fastConfig()
	config.MaintenanceInterval = time.Hour
	provider := &recordingProvider{}
	startWorker(t, pool, provider, config)
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 3)
	waitForStatus(t, pool, id, "completed")
}

func TestWorkerStopsAndReleasesUnsentMessages(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 20)
	config := fastConfig()
	config.SendInterval = 200 * time.Millisecond
	config.ProviderTimeout = 5 * time.Second
	called := make(chan struct{}, 20)
	provider := &recordingProvider{answer: func(ctx context.Context, _ delivery.Message, _ int) error {
		called <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}}
	stop := startWorker(t, pool, provider, config)
	select {
	case <-called:
	case <-time.After(10 * time.Second):
		t.Fatal("provider was not called")
	}
	started := time.Now()
	stop()
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("stop took %s", elapsed)
	}
	inFlight := len(provider.snapshot())
	requireCounts(t, pool, id, map[string]int{"sending": inFlight, "queued": 20 - inFlight})
	var attempted int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE attempts > 0`).Scan(&attempted); err != nil || attempted != 0 {
		t.Fatalf("messages with attempts = %d (%v), want 0", attempted, err)
	}
}

func TestWorkerTimesOutASlowCall(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 1)
	config := fastConfig()
	config.ProviderTimeout = 20 * time.Millisecond
	provider := &recordingProvider{answer: func(ctx context.Context, _ delivery.Message, _ int) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	startWorker(t, pool, provider, config)
	waitForStatus(t, pool, id, "failed")
	provider.requireCallsPerMessage(t, 1, 3)
}

// The whole path against the fake provider with errors and lost answers.
func TestWorkerDeliversThroughAnUnreliableProvider(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	provider := mockprovider.New(mockprovider.Config{ErrorRate: 0.4, Latency: time.Millisecond}, slog.New(slog.DiscardHandler))
	server := httptest.NewServer(provider.Handler())
	t.Cleanup(server.Close)
	id := createCampaign(t, pool, "sending", delivery.ChannelSMS, 60)
	addMessages(t, pool, id, delivery.ChannelEmail, 60)
	config := fastConfig()
	config.MaxAttempts = 20
	startWorker(t, pool, delivery.NewHTTPProvider(server.URL), config)
	waitForStatus(t, pool, id, "completed")
	requireCounts(t, pool, id, map[string]int{"sent": 120})
	repeated := 0
	keys := map[string]bool{}
	for _, message := range provider.Received() {
		keys[message.IdempotencyKey] = true
		if message.Calls > 1 {
			repeated++
		}
	}
	if len(keys) != 120 || len(provider.Received()) != 120 {
		t.Errorf("provider accepted %d messages of %d keys, want 120", len(provider.Received()), len(keys))
	}
	if repeated == 0 {
		t.Error("no key was repeated, so the lost-answer path was not exercised")
	}
}

func TestNewWorkerRejectsAnUnsafeConfig(t *testing.T) {
	pool := storetest.NewDB(t).Pool
	logger := slog.New(slog.DiscardHandler)
	if _, err := delivery.NewWorker(pool, &recordingProvider{}, delivery.DefaultConfig(), logger); err != nil {
		t.Fatalf("DefaultConfig: %v", err)
	}
	for name, change := range map[string]func(*delivery.Config){
		"timeout reaches the lease": func(c *delivery.Config) { c.ProviderTimeout = c.Lease },
		"batch outlasts the lease":  func(c *delivery.Config) { c.BatchSize = 10_000 },
		"no batch":                  func(c *delivery.Config) { c.BatchSize = 0 },
		"no interval":               func(c *delivery.Config) { c.SendInterval = 0 },
		"no timeout":                func(c *delivery.Config) { c.ProviderTimeout = 0 },
		"no attempts":               func(c *delivery.Config) { c.MaxAttempts = 0 },
		"no backoff":                func(c *delivery.Config) { c.Backoff = 0 },
		"no poll interval":          func(c *delivery.Config) { c.PollInterval = 0 },
		"no maintenance interval":   func(c *delivery.Config) { c.MaintenanceInterval = 0 },
	} {
		config := delivery.DefaultConfig()
		change(&config)
		if _, err := delivery.NewWorker(pool, &recordingProvider{}, config, logger); err == nil {
			t.Errorf("%s: NewWorker accepted %+v", name, config)
		}
	}
}

func TestDefaultConfigKeepsTheRateLimit(t *testing.T) {
	if perSecond := int(time.Second / delivery.DefaultConfig().SendInterval); perSecond < 90 || perSecond > 99 {
		t.Fatalf("rate = %d per second, want 90..99", perSecond)
	}
}
