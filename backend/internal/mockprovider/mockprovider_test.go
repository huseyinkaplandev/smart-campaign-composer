package mockprovider_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"smart-campaign-composer/backend/internal/mockprovider"
)

func newServer(config mockprovider.Config) *mockprovider.Server {
	return mockprovider.New(config, slog.New(slog.DiscardHandler))
}

func send(server *mockprovider.Server, path, key, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	return recorder
}

const (
	smsBody   = `{"to":"+905550000001","body":"Merhaba"}`
	emailBody = `{"to":"a@example.com","subject":"Konu","preheader":"Ön","body":"Gövde"}`
)

func messageID(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var answer struct {
		MessageID string `json:"message_id"`
	}
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", recorder.Code, recorder.Body)
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil || answer.MessageID == "" {
		t.Fatalf("answer = %s (%v), want a message_id", recorder.Body, err)
	}
	return answer.MessageID
}

func TestARepeatedKeyIsAcceptedOnce(t *testing.T) {
	server := newServer(mockprovider.Config{})
	first := messageID(t, send(server, "/sms", "key-1", smsBody))
	if again := messageID(t, send(server, "/sms", "key-1", smsBody)); again != first {
		t.Errorf("second answer = %q, want %q", again, first)
	}
	if other := messageID(t, send(server, "/email", "key-2", emailBody)); other == first {
		t.Errorf("another key got the same message id %q", other)
	}
	got := server.Received()
	want := []mockprovider.Received{
		{IdempotencyKey: "key-1", Channel: "sms", To: "+905550000001", MessageID: first, Calls: 2},
	}
	if len(got) != 2 || got[0] != want[0] || got[1].Channel != "email" || got[1].Calls != 1 {
		t.Fatalf("received = %+v", got)
	}

	listed := httptest.NewRecorder()
	server.Handler().ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/received", nil))
	var decoded []mockprovider.Received
	if err := json.Unmarshal(listed.Body.Bytes(), &decoded); err != nil || len(decoded) != 2 || decoded[0] != want[0] {
		t.Fatalf("GET /received = %s (%v)", listed.Body, err)
	}
}

func TestConcurrentCallsWithOneKeyAreAcceptedOnce(t *testing.T) {
	server := newServer(mockprovider.Config{})
	var group sync.WaitGroup
	for range 50 {
		group.Go(func() { send(server, "/sms", "key", smsBody) })
	}
	group.Wait()
	if got := server.Received(); len(got) != 1 || got[0].Calls != 50 {
		t.Fatalf("received = %+v, want one message after 50 calls", got)
	}
}

func TestBadRequestsAreRejected(t *testing.T) {
	server := newServer(mockprovider.Config{})
	for name, test := range map[string]struct{ path, key, body string }{
		"no key":     {"/sms", "", smsBody},
		"not json":   {"/sms", "key", "{"},
		"no to":      {"/sms", "key", `{"body":"x"}`},
		"no body":    {"/sms", "key", `{"to":"x"}`},
		"no subject": {"/email", "key", `{"to":"x","body":"x"}`},
	} {
		if got := send(server, test.path, test.key, test.body).Code; got != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, got)
		}
	}
	if got := server.Received(); len(got) != 0 {
		t.Errorf("received = %+v, want none", got)
	}
}

func TestErrorsHappenBeforeAndAfterAccepting(t *testing.T) {
	server := newServer(mockprovider.Config{ErrorRate: 1})
	const calls = 200
	for index := range calls {
		if got := send(server, "/sms", fmt.Sprint(index), smsBody).Code; got != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", got)
		}
	}
	if accepted := len(server.Received()); accepted < 50 || accepted > 150 {
		t.Fatalf("accepted %d of %d failed calls, want about half", accepted, calls)
	}
}

func TestErrorRateIsAShare(t *testing.T) {
	server := newServer(mockprovider.Config{ErrorRate: 0.2})
	failed := 0
	for index := range 1000 {
		if send(server, "/sms", fmt.Sprint(index), smsBody).Code != http.StatusOK {
			failed++
		}
	}
	if failed < 120 || failed > 280 {
		t.Fatalf("%d of 1000 calls failed, want about 200", failed)
	}
}

func TestLatencyIsAdded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server := newServer(mockprovider.Config{Latency: 70 * time.Millisecond})
		started := time.Now()
		messageID(t, send(server, "/sms", "key", smsBody))
		if waited := time.Since(started); waited != 70*time.Millisecond {
			t.Fatalf("answer took %s, want 70ms", waited)
		}
	})
}

func TestHealthIsServed(t *testing.T) {
	recorder := httptest.NewRecorder()
	newServer(mockprovider.Config{}).Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
}
