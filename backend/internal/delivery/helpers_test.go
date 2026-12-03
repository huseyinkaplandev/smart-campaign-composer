package delivery_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/delivery"
)

// createCampaign returns a campaign in the status with queued messages of one
// channel to new users. The status is set last, so a running worker never sees
// the campaign half built.
func createCampaign(t *testing.T, pool *pgxpool.Pool, status string, channel delivery.Channel, count int) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO campaigns (brief) VALUES ('x') RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("insert campaign: %v", err)
	}
	addMessages(t, pool, id, channel, count)
	setStatus(t, pool, id, status)
	return id
}

func addMessages(t *testing.T, pool *pgxpool.Pool, id int64, channel delivery.Channel, count int) {
	t.Helper()
	mustExec(t, pool,
		`WITH added AS (
		     INSERT INTO users (first_name, last_name, city) SELECT 'A', 'B', 'Ankara' FROM generate_series(1, $3) RETURNING id)
		 INSERT INTO messages (campaign_id, channel, user_id, recipient, rendered_subject, rendered_preheader, rendered_body)
		 SELECT $1, $2::text, id, 'to-' || id,
		        CASE WHEN $2::text = 'email' THEN 'Konu' END, CASE WHEN $2::text = 'email' THEN 'Ön' END, 'Gövde'
		 FROM added`, id, channel, count)
}

func setStatus(t *testing.T, pool *pgxpool.Pool, id int64, status string) {
	t.Helper()
	mustExec(t, pool, `UPDATE campaigns SET status = $2 WHERE id = $1`, id, status)
}

func mustExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// stick leaves every message as a worker that died in the middle of a call.
func stick(t *testing.T, pool *pgxpool.Pool, id int64, lockedUntil string) {
	t.Helper()
	mustExec(t, pool, `UPDATE messages SET status = 'sending', claim_id = gen_random_uuid(),
	    locked_until = now() + $2::text::interval WHERE campaign_id = $1`, id, lockedUntil)
}

func campaignStatus(t *testing.T, pool *pgxpool.Pool, id int64) string {
	t.Helper()
	var status string
	if err := pool.QueryRow(context.Background(), `SELECT status FROM campaigns WHERE id = $1`, id).Scan(&status); err != nil {
		t.Fatalf("read campaign: %v", err)
	}
	return status
}

func messageCounts(t *testing.T, pool *pgxpool.Pool, id int64) map[string]int {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT status, count(*) FROM messages WHERE campaign_id = $1 GROUP BY status`, id)
	if err != nil {
		t.Fatalf("count messages: %v", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			t.Fatalf("count messages: %v", err)
		}
		counts[status] = count
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	return counts
}

func requireCounts(t *testing.T, pool *pgxpool.Pool, id int64, want map[string]int) {
	t.Helper()
	got := messageCounts(t, pool, id)
	if len(got) != len(want) {
		t.Fatalf("messages = %v, want %v", got, want)
	}
	for status, count := range want {
		if got[status] != count {
			t.Fatalf("messages = %v, want %v", got, want)
		}
	}
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForStatus(t *testing.T, pool *pgxpool.Pool, id int64, want string) {
	t.Helper()
	waitFor(t, "campaign status "+want, func() bool { return campaignStatus(t, pool, id) == want })
}

func fastConfig() delivery.Config {
	return delivery.Config{
		BatchSize: 20, SendInterval: 100 * time.Microsecond, Lease: 10 * time.Second, ProviderTimeout: 2 * time.Second,
		MaxAttempts: 3, Backoff: time.Millisecond, PollInterval: 5 * time.Millisecond, MaintenanceInterval: 10 * time.Millisecond,
	}
}

// startWorker runs a worker until the returned function is called or the test
// ends. The function waits for Run to return.
func startWorker(t *testing.T, pool *pgxpool.Pool, provider delivery.Provider, config delivery.Config) func() {
	t.Helper()
	worker, err := delivery.NewWorker(pool, provider, config, slog.New(slog.NewTextHandler(t.Output(), nil)))
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx)
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Error("Run did not return after cancel")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// recordingProvider counts the calls of every message and answers with answer.
type recordingProvider struct {
	answer func(ctx context.Context, message delivery.Message, call int) error

	mutex sync.Mutex
	calls map[string]int
}

func (p *recordingProvider) Send(ctx context.Context, message delivery.Message) (string, error) {
	p.mutex.Lock()
	if p.calls == nil {
		p.calls = map[string]int{}
	}
	p.calls[message.ID]++
	call := p.calls[message.ID]
	p.mutex.Unlock()
	if p.answer != nil {
		if err := p.answer(ctx, message, call); err != nil {
			return "", err
		}
	}
	return "provider-" + message.ID, nil
}

func (p *recordingProvider) snapshot() map[string]int {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	copied := make(map[string]int, len(p.calls))
	for id, calls := range p.calls {
		copied[id] = calls
	}
	return copied
}

func (p *recordingProvider) requireCallsPerMessage(t *testing.T, messages, calls int) {
	t.Helper()
	got := p.snapshot()
	if len(got) != messages {
		t.Errorf("provider saw %d messages, want %d", len(got), messages)
	}
	for id, count := range got {
		if count != calls {
			t.Errorf("provider was called %d times for %s, want %d", count, id, calls)
		}
	}
}

const waitLimit = 20 * time.Second

var errUnavailable = errors.New("provider status 503")
