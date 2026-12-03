package delivery

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
)

// Config holds the timing of a Worker.
type Config struct {
	// BatchSize is how many messages of a channel are claimed at once.
	BatchSize int
	// SendInterval separates two provider calls of a channel, retries included.
	SendInterval time.Duration
	// Lease is how long a claimed message belongs to its claim.
	Lease time.Duration
	// ProviderTimeout limits one provider call.
	ProviderTimeout time.Duration
	// MaxAttempts is how many failed calls make a message failed.
	MaxAttempts int
	// Backoff is the wait after the first failed call; it doubles every time.
	Backoff time.Duration
	// PollInterval is the wait when the queue of a channel is empty.
	PollInterval time.Duration
	// MaintenanceInterval separates two rounds of recovery and finishing.
	MaintenanceInterval time.Duration
}

// DefaultConfig follows docs/architecture.md.
func DefaultConfig() Config {
	return Config{
		BatchSize:           50,
		SendInterval:        time.Second / 95,
		Lease:               30 * time.Second,
		ProviderTimeout:     5 * time.Second,
		MaxAttempts:         5,
		Backoff:             time.Second,
		PollInterval:        500 * time.Millisecond,
		MaintenanceInterval: 5 * time.Second,
	}
}

const (
	// resultTimeout limits the write of a result, which outlives a shutdown.
	resultTimeout       = 5 * time.Second
	resultRetryInterval = 50 * time.Millisecond
	maxBackoff          = time.Minute
)

func (c Config) validate() error {
	if c.BatchSize < 1 || c.MaxAttempts < 1 {
		return errors.New("delivery: BatchSize and MaxAttempts must be positive")
	}
	for _, duration := range []time.Duration{
		c.SendInterval, c.Lease, c.ProviderTimeout, c.Backoff, c.PollInterval, c.MaintenanceInterval,
	} {
		if duration <= 0 {
			return errors.New("delivery: every duration must be positive")
		}
	}
	// A call that outlives its lease could overlap with the next claim (DECISIONS #32).
	if time.Duration(c.BatchSize)*c.SendInterval+c.ProviderTimeout >= c.Lease {
		return errors.New("delivery: Lease must outlast a batch and ProviderTimeout")
	}
	return nil
}

// Worker sends queued messages. Several workers never send a message twice,
// but each has its own rate limit, so only one may run (DECISIONS #15).
type Worker struct {
	pool     *pgxpool.Pool
	provider Provider
	config   Config
	logger   *slog.Logger
}

// NewWorker returns an error when the config could break a delivery rule.
func NewWorker(pool *pgxpool.Pool, provider Provider, config Config, logger *slog.Logger) (*Worker, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	return &Worker{pool: pool, provider: provider, config: config, logger: logger}, nil
}

// Run sends messages until ctx is cancelled and returns after every call ended.
func (w *Worker) Run(ctx context.Context) {
	w.maintain(ctx)
	var group sync.WaitGroup
	for _, channel := range []Channel{ChannelSMS, ChannelEmail} {
		group.Go(func() { w.deliver(ctx, channel) })
	}
	group.Go(func() {
		for wait(ctx, w.config.MaintenanceInterval) {
			w.maintain(ctx)
		}
	})
	group.Wait()
}

// maintain repairs what a dead worker left: expired claims and campaigns whose
// last message ended without the finishing update.
func (w *Worker) maintain(ctx context.Context) {
	recovered, err := RecoverExpired(ctx, w.pool)
	if err != nil {
		w.logError(ctx, "message recovery failed", err)
	}
	if recovered > 0 {
		w.logger.Warn("messages recovered", "count", recovered)
	}
	w.finish(ctx)
}

func (w *Worker) finish(ctx context.Context) {
	finished, err := campaign.FinishDelivered(ctx, w.pool)
	if err != nil {
		w.logError(ctx, "campaign finish failed", err)
	}
	if finished > 0 {
		w.logger.Info("campaigns finished", "count", finished)
	}
}

func (w *Worker) deliver(ctx context.Context, channel Channel) {
	ticker := time.NewTicker(w.config.SendInterval)
	defer ticker.Stop()
	for wait(ctx, w.deliverBatch(ctx, channel, ticker.C)) {
	}
}

// deliverBatch returns how long to wait before the next batch. The context of
// the batch ends with the lease, so no call outlives its claim.
func (w *Worker) deliverBatch(ctx context.Context, channel Channel, tick <-chan time.Time) time.Duration {
	batch, cancel := context.WithTimeout(ctx, w.config.Lease)
	defer cancel()
	messages, err := Claim(batch, w.pool, channel, w.config.BatchSize, w.config.Lease)
	if err != nil {
		w.logError(ctx, "message claim failed", err)
	}
	if len(messages) == 0 {
		return w.config.PollInterval
	}

	var pause atomic.Int64
	var group sync.WaitGroup
	unsent := pace(batch, tick, messages, func(message Message) bool {
		if pause.Load() > 0 {
			return false
		}
		group.Go(func() {
			if throttled := w.send(batch, message); throttled > 0 {
				pause.Store(int64(throttled))
			}
		})
		return true
	})
	group.Wait()
	for _, message := range unsent {
		w.record(ctx, message, func(ctx context.Context) (bool, error) { return release(ctx, w.pool, message) })
	}
	w.finish(ctx)
	if pause.Load() > 0 {
		w.logger.Warn("channel throttled", "channel", channel, "wait", time.Duration(pause.Load()))
	}
	return time.Duration(pause.Load())
}

// pace calls send for one message per tick and returns the messages that send
// refused or that were left when ctx ended.
func pace(ctx context.Context, tick <-chan time.Time, messages []Message, send func(Message) bool) []Message {
	for index, message := range messages {
		select {
		case <-ctx.Done():
			return messages[index:]
		case <-tick:
		}
		if ctx.Err() != nil || !send(message) {
			return messages[index:]
		}
	}
	return nil
}

// send calls the provider and records the result. It returns how long the
// channel must pause, or 0.
func (w *Worker) send(batch context.Context, message Message) time.Duration {
	call, cancel := context.WithTimeout(batch, w.config.ProviderTimeout)
	defer cancel()
	providerMessageID, err := w.provider.Send(call, message)

	var throttled *ThrottledError
	switch {
	case err == nil:
		w.record(batch, message, func(ctx context.Context) (bool, error) {
			return markSent(ctx, w.pool, message, providerMessageID)
		})
	case errors.As(err, &throttled):
		w.record(batch, message, func(ctx context.Context) (bool, error) { return release(ctx, w.pool, message) })
		return max(throttled.RetryAfter, time.Millisecond)
	case batch.Err() != nil:
		// The worker stops or the lease ended, so the call was cut off and its
		// result is unknown. RecoverExpired returns the message to the queue.
	case errors.Is(err, ErrRejected) || message.Attempts+1 >= w.config.MaxAttempts:
		w.record(batch, message, func(ctx context.Context) (bool, error) {
			return markFailed(ctx, w.pool, message, err.Error())
		})
	default:
		w.record(batch, message, func(ctx context.Context) (bool, error) {
			return scheduleRetry(ctx, w.pool, message, err.Error(), w.backoff(message.Attempts))
		})
	}
	return 0
}

// record writes a result even when ctx is cancelled, because the call was made.
// It tries again after an error: a lost result means a second call.
func (w *Worker) record(ctx context.Context, message Message, write func(context.Context) (bool, error)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), resultTimeout)
	defer cancel()
	for {
		written, err := write(ctx)
		if err == nil {
			if !written {
				w.logger.Warn("message belongs to another claim", "message_id", message.ID)
			}
			return
		}
		if !wait(ctx, resultRetryInterval) {
			w.logger.Error("message result was not written", "message_id", message.ID, "error", err)
			return
		}
	}
}

// backoff doubles after every attempt and takes a random half off, so retries
// of one outage do not come back together.
func (w *Worker) backoff(attempts int) time.Duration {
	full := w.config.Backoff
	for range attempts {
		full = min(2*full, maxBackoff)
	}
	return full/2 + rand.N(full/2+1)
}

func (w *Worker) logError(ctx context.Context, message string, err error) {
	if ctx.Err() == nil {
		w.logger.Error(message, "error", err)
	}
}

// wait reports whether ctx is still alive after the duration.
func wait(ctx context.Context, duration time.Duration) bool {
	if duration <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
