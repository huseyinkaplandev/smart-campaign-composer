package mock_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segment"
)

// variantBrief holds no link, so every valid variant must pass Parse without one.
const variantBrief = "İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder."

const variantCount = 3

type variant struct {
	SMSBody      string
	EmailSubject string
	EmailBody    string
}

func requestFor(purpose llm.Purpose) llm.Request {
	return llm.Request{Purpose: purpose, Model: modelUnderTest}
}

// variantFromResponse checks that the response is a ready content answer for
// the brief and returns its three texts. It does not touch testing.T, so
// goroutines can use it.
func variantFromResponse(response llm.Response) (variant, error) {
	if response.StopReason != llm.StopEndTurn || response.Model != modelUnderTest {
		return variant{}, fmt.Errorf("response = %+v, want stop reason %q and model %q",
			response, llm.StopEndTurn, modelUnderTest)
	}
	parsed, errs := content.Parse(response.Text, variantBrief)
	if len(errs) != 0 {
		return variant{}, fmt.Errorf("content.Parse errors = %+v, text %q", errs, response.Text)
	}
	if length := utf8.RuneCountInString(parsed.SMS.Body); length > 160 {
		return variant{}, fmt.Errorf("sms body has %d characters, want at most 160", length)
	}
	return variant{SMSBody: parsed.SMS.Body, EmailSubject: parsed.Email.Subject, EmailBody: parsed.Email.Body}, nil
}

func nextVariant(t *testing.T, client *mock.Client) variant {
	t.Helper()
	response, err := client.Complete(context.Background(), requestFor(llm.PurposeContent))
	if err != nil {
		t.Fatalf("Complete(content): %v", err)
	}
	got, err := variantFromResponse(response)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func nextVariants(t *testing.T, client *mock.Client, count int) []variant {
	t.Helper()
	got := make([]variant, count)
	for index := range got {
		got[index] = nextVariant(t, client)
	}
	return got
}

func requireDistinctVariants(t *testing.T, got []variant) {
	t.Helper()
	for first := range got {
		for second := first + 1; second < len(got); second++ {
			if got[first].SMSBody == got[second].SMSBody {
				t.Errorf("calls %d and %d have the same sms body %q", first+1, second+1, got[first].SMSBody)
			}
			if got[first].EmailSubject == got[second].EmailSubject {
				t.Errorf("calls %d and %d have the same email subject %q", first+1, second+1, got[first].EmailSubject)
			}
			if got[first].EmailBody == got[second].EmailBody {
				t.Errorf("calls %d and %d have the same email body %q", first+1, second+1, got[first].EmailBody)
			}
		}
	}
}

func TestValidContentRotatesThroughThreeDistinctVariants(t *testing.T) {
	got := nextVariants(t, mock.New(mock.ScenarioValid), 7)

	requireDistinctVariants(t, got[:variantCount])
	for index := variantCount; index < len(got); index++ {
		if got[index] != got[index-variantCount] {
			t.Errorf("call %d = %+v, want call %d (rotation of %d variants) %+v",
				index+1, got[index], index+1-variantCount, variantCount, got[index-variantCount])
		}
	}
}

func TestEveryContentVariantIsReadyAndFitsTheSmsLimit(t *testing.T) {
	client := mock.New(mock.ScenarioValid)
	for call := 1; call <= 2*variantCount; call++ {
		response, err := client.Complete(context.Background(), requestFor(llm.PurposeContent))
		if err != nil {
			t.Fatalf("call %d: %v", call, err)
		}
		if _, err := variantFromResponse(response); err != nil {
			t.Errorf("call %d: %v", call, err)
		}
	}
}

func TestFreshClientsStartWithTheSameFirstVariant(t *testing.T) {
	advanced := mock.New(mock.ScenarioValid)
	first := nextVariant(t, advanced)
	nextVariants(t, advanced, 4)

	for index := range 2 {
		if got := nextVariant(t, mock.New(mock.ScenarioValid)); got != first {
			t.Errorf("fresh client %d first variant = %+v, want %+v", index+1, got, first)
		}
	}
}

func TestSegmentAnswersDoNotRotate(t *testing.T) {
	client := mock.New(mock.ScenarioValid)
	want, err := mock.New(mock.ScenarioValid).Complete(context.Background(), requestFor(llm.PurposeSegment))
	if err != nil {
		t.Fatalf("reference segment call: %v", err)
	}
	if got := decodeProposal(t, want.Text); got.Outcome != segment.OutcomeRule {
		t.Fatalf("reference outcome = %q, want %q", got.Outcome, segment.OutcomeRule)
	}

	for call := 1; call <= 5; call++ {
		got, err := client.Complete(context.Background(), requestFor(llm.PurposeSegment))
		if err != nil {
			t.Fatalf("segment call %d: %v", call, err)
		}
		if got != want {
			t.Errorf("segment call %d = %+v, want %+v", call, got, want)
		}
		nextVariant(t, client)
	}
}

func TestSegmentCallsDoNotAdvanceTheContentRotation(t *testing.T) {
	want := nextVariants(t, mock.New(mock.ScenarioValid), variantCount+1)
	requireDistinctVariants(t, want[:variantCount])

	client := mock.New(mock.ScenarioValid)
	segmentsBefore := []int{1, 1, 2, 3}
	for index, count := range segmentsBefore {
		for range count {
			if _, err := client.Complete(context.Background(), requestFor(llm.PurposeSegment)); err != nil {
				t.Fatalf("segment call before content call %d: %v", index+1, err)
			}
		}
		if got := nextVariant(t, client); got != want[index] {
			t.Errorf("content call %d after %d segment calls = %+v, want %+v", index+1, count, got, want[index])
		}
	}
}

func TestFailureScenariosDoNotRotate(t *testing.T) {
	for _, scenario := range []mock.Scenario{
		mock.ScenarioContentTooLong, mock.ScenarioEmptyField, mock.ScenarioUnknownVariable,
		mock.ScenarioUnfilledPlaceholder, mock.ScenarioInventedLink, mock.ScenarioMalformed,
		mock.ScenarioRefusal, mock.ScenarioMaxTokens,
	} {
		t.Run(string(scenario), func(t *testing.T) {
			client := mock.New(scenario)
			first, err := client.Complete(context.Background(), requestFor(llm.PurposeContent))
			if err != nil {
				t.Fatalf("call 1: %v", err)
			}
			for call := 2; call <= 4; call++ {
				got, err := client.Complete(context.Background(), requestFor(llm.PurposeContent))
				if err != nil {
					t.Fatalf("call %d: %v", call, err)
				}
				if got != first {
					t.Errorf("call %d = %+v, want call 1 %+v", call, got, first)
				}
			}
		})
	}
}

func TestSegmentOnlyScenariosPlayValidContentAndRotate(t *testing.T) {
	want := nextVariants(t, mock.New(mock.ScenarioValid), variantCount+1)
	requireDistinctVariants(t, want[:variantCount])

	for _, scenario := range []mock.Scenario{
		mock.ScenarioUnknownCity, mock.ScenarioUnknownField, mock.ScenarioLimitOverflow, mock.ScenarioTooVague,
	} {
		t.Run(string(scenario), func(t *testing.T) {
			got := nextVariants(t, mock.New(scenario), variantCount+1)
			for index := range got {
				if got[index] != want[index] {
					t.Errorf("call %d = %+v, want the valid scenario's %+v", index+1, got[index], want[index])
				}
			}
		})
	}
}

func TestContentRotationIsSafeForConcurrentUse(t *testing.T) {
	const calls = 30
	client := mock.New(mock.ScenarioValid)

	var group sync.WaitGroup
	results := make(chan variant, calls)
	failures := make(chan error, calls)
	for range calls {
		group.Add(1)
		go func() {
			defer group.Done()
			response, err := client.Complete(context.Background(), requestFor(llm.PurposeContent))
			if err != nil {
				failures <- err
				return
			}
			got, err := variantFromResponse(response)
			if err != nil {
				failures <- err
				return
			}
			results <- got
		}()
	}
	group.Wait()
	close(results)
	close(failures)

	for err := range failures {
		t.Errorf("concurrent call failed: %v", err)
	}
	counts := map[variant]int{}
	for got := range results {
		counts[got]++
	}
	if len(counts) != variantCount {
		t.Errorf("got %d distinct variants, want %d: %+v", len(counts), variantCount, counts)
	}
	for got, count := range counts {
		if count != calls/variantCount {
			t.Errorf("variant %+v answered %d times, want %d", got, count, calls/variantCount)
		}
	}
}

func TestWithDelayMakesCompleteTakeAtLeastTheDelay(t *testing.T) {
	const delay = 30 * time.Millisecond
	for _, purpose := range []llm.Purpose{llm.PurposeContent, llm.PurposeSegment} {
		t.Run(fmt.Sprintf("purpose %q", purpose), func(t *testing.T) {
			want, err := mock.New(mock.ScenarioValid).Complete(context.Background(), requestFor(purpose))
			if err != nil {
				t.Fatalf("reference call: %v", err)
			}

			client := mock.New(mock.ScenarioValid, mock.WithDelay(delay))
			started := time.Now()
			got, err := client.Complete(context.Background(), requestFor(purpose))
			elapsed := time.Since(started)
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			if elapsed < delay {
				t.Errorf("Complete took %v, want at least %v", elapsed, delay)
			}
			if got != want {
				t.Errorf("response with a delay = %+v, want the same answer as without: %+v", got, want)
			}
		})
	}
}

func TestWithDelayAppliesToEveryCallOfOneClient(t *testing.T) {
	const delay = 30 * time.Millisecond
	client := mock.New(mock.ScenarioValid, mock.WithDelay(delay))
	for call := 1; call <= 3; call++ {
		started := time.Now()
		if _, err := client.Complete(context.Background(), requestFor(llm.PurposeContent)); err != nil {
			t.Fatalf("call %d: %v", call, err)
		}
		if elapsed := time.Since(started); elapsed < delay {
			t.Errorf("call %d took %v, want at least %v", call, elapsed, delay)
		}
	}
}

func TestCompleteAnswersWithoutADelay(t *testing.T) {
	tests := []struct {
		name    string
		options []mock.Option
	}{
		{"no option", nil},
		{"zero delay", []mock.Option{mock.WithDelay(0)}},
	}
	for _, test := range tests {
		for _, purpose := range []llm.Purpose{llm.PurposeContent, llm.PurposeSegment} {
			t.Run(fmt.Sprintf("%s purpose %q", test.name, purpose), func(t *testing.T) {
				got, err := mock.New(mock.ScenarioValid, test.options...).Complete(context.Background(), requestFor(purpose))
				if err != nil {
					t.Fatalf("Complete: %v", err)
				}
				if got.StopReason != llm.StopEndTurn || got.Model != modelUnderTest || got.Text == "" {
					t.Fatalf("response = %+v, want an end_turn answer for model %q", got, modelUnderTest)
				}
			})
		}
	}
}

func TestWithDelayStopsWaitingWhenTheContextEnds(t *testing.T) {
	const (
		delay    = 10 * time.Second
		patience = 5 * time.Second
	)
	tests := []struct {
		name       string
		newContext func() (context.Context, context.CancelFunc)
		want       error
	}{
		{
			name: "canceled after a few milliseconds",
			newContext: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				time.AfterFunc(10*time.Millisecond, cancel)
				return ctx, cancel
			},
			want: context.Canceled,
		},
		{
			name: "deadline after a few milliseconds",
			newContext: func() (context.Context, context.CancelFunc) {
				return context.WithTimeout(context.Background(), 20*time.Millisecond)
			},
			want: context.DeadlineExceeded,
		},
	}
	for _, test := range tests {
		for _, purpose := range []llm.Purpose{llm.PurposeContent, llm.PurposeSegment} {
			t.Run(fmt.Sprintf("%s purpose %q", test.name, purpose), func(t *testing.T) {
				ctx, cancel := test.newContext()
				defer cancel()
				client := mock.New(mock.ScenarioValid, mock.WithDelay(delay))

				started := time.Now()
				_, err := client.Complete(ctx, requestFor(purpose))
				elapsed := time.Since(started)

				if !errors.Is(err, test.want) {
					t.Fatalf("error = %v, want %v", err, test.want)
				}
				if elapsed >= patience {
					t.Errorf("Complete returned after %v, want well before the %v delay", elapsed, delay)
				}
			})
		}
	}
}
