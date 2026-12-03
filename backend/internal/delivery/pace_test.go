package delivery

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// At most 100 messages of a channel in any one-second window (CLAUDE.md
// invariant 6), also right after an idle time that filled the ticker.
func TestPaceKeepsEverySecondUnderTheLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := time.NewTicker(DefaultConfig().SendInterval)
		defer ticker.Stop()
		var calls []time.Time
		send := func(Message) bool { calls = append(calls, time.Now()); return true }
		for _, idle := range []time.Duration{0, 1500 * time.Millisecond, 7 * time.Millisecond} {
			time.Sleep(idle)
			for range 5 {
				if unsent := pace(t.Context(), ticker.C, make([]Message, 50), send); len(unsent) != 0 {
					t.Fatalf("unsent = %d, want 0", len(unsent))
				}
			}
		}
		if len(calls) != 750 {
			t.Fatalf("calls = %d, want 750", len(calls))
		}
		for first := range calls {
			last := first
			for last < len(calls) && calls[last].Sub(calls[first]) < time.Second {
				last++
			}
			if last-first > 100 {
				t.Fatalf("%d calls in the second from call %d, want at most 100", last-first, first)
			}
		}
	})
}

func TestPaceReturnsTheRestWhenSendStops(t *testing.T) {
	tick := make(chan time.Time, 3)
	for range 3 {
		tick <- time.Now()
	}
	messages := []Message{{ID: "1"}, {ID: "2"}, {ID: "3"}}
	unsent := pace(context.Background(), tick, messages, func(message Message) bool { return message.ID != "2" })
	if len(unsent) != 2 || unsent[0].ID != "2" || unsent[1].ID != "3" {
		t.Fatalf("unsent = %+v, want messages 2 and 3", unsent)
	}
}

func TestPaceSendsNothingAfterCancel(t *testing.T) {
	tick := make(chan time.Time, 100)
	for range 100 {
		tick <- time.Now()
	}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	unsent := pace(ctx, tick, make([]Message, 100), func(Message) bool {
		calls++
		cancel()
		return true
	})
	if calls != 1 || len(unsent) != 99 {
		t.Fatalf("calls = %d, unsent = %d; want 1 and 99", calls, len(unsent))
	}
}
