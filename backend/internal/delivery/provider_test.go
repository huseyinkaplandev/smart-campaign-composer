package delivery_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/delivery"
)

func TestHTTPProviderSendsTheMessage(t *testing.T) {
	tests := map[string]struct {
		message delivery.Message
		path    string
		body    map[string]string
	}{
		"sms": {
			delivery.Message{ID: "key-1", Channel: delivery.ChannelSMS, Recipient: "+905550000001", Body: "Merhaba"},
			"/sms", map[string]string{"to": "+905550000001", "body": "Merhaba"},
		},
		"email": {
			delivery.Message{ID: "key-2", Channel: delivery.ChannelEmail, Recipient: "a@example.com", Subject: "Konu", Preheader: "Ön", Body: "Gövde"},
			"/email", map[string]string{"to": "a@example.com", "subject": "Konu", "preheader": "Ön", "body": "Gövde"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var gotPath, gotMethod, gotKey, gotType string
			var gotBody map[string]string
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				gotPath, gotMethod = request.URL.Path, request.Method
				gotKey, gotType = request.Header.Get("Idempotency-Key"), request.Header.Get("Content-Type")
				_ = json.NewDecoder(request.Body).Decode(&gotBody)
				_, _ = writer.Write([]byte(`{"message_id":"p-1"}`))
			}))
			t.Cleanup(server.Close)
			id, err := delivery.NewHTTPProvider(server.URL+"/").Send(context.Background(), test.message)
			if err != nil || id != "p-1" {
				t.Fatalf("Send = %q, %v; want p-1", id, err)
			}
			if gotPath != test.path || gotMethod != "POST" || gotKey != test.message.ID || gotType != "application/json" {
				t.Errorf("request = %s %s, key %q, type %q", gotMethod, gotPath, gotKey, gotType)
			}
			if !reflect.DeepEqual(gotBody, test.body) {
				t.Errorf("body = %v, want %v", gotBody, test.body)
			}
		})
	}
}

func TestHTTPProviderClassifiesTheAnswer(t *testing.T) {
	tests := map[string]struct {
		status     int
		retryAfter string
		body       string
		rejected   bool
		throttled  time.Duration
	}{
		"server error":      {status: 503},
		"redirect":          {status: 302},
		"no message id":     {status: 200, body: `{}`},
		"not json":          {status: 200, body: `<html>`},
		"request timeout":   {status: 408},
		"rejected":          {status: 400, rejected: true},
		"unknown recipient": {status: 422, rejected: true},
		"throttled":         {status: 429, retryAfter: "2", throttled: 2 * time.Second},
		"throttled, no wait given": {
			status: 429, throttled: time.Second,
		},
		"throttled, wait is not a number": {status: 429, retryAfter: "soon", throttled: time.Second},
		"throttled, negative wait":        {status: 429, retryAfter: "-5", throttled: time.Second},
		"throttled, endless wait":         {status: 429, retryAfter: "999999999", throttled: time.Minute},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				calls++
				if test.retryAfter != "" {
					writer.Header().Set("Retry-After", test.retryAfter)
				}
				writer.Header().Set("Location", "/elsewhere")
				writer.WriteHeader(test.status)
				_, _ = writer.Write([]byte(test.body))
			}))
			t.Cleanup(server.Close)
			_, err := delivery.NewHTTPProvider(server.URL).Send(context.Background(),
				delivery.Message{ID: "key", Channel: delivery.ChannelSMS, Recipient: "+905550000001", Body: "secret text"})
			if err == nil {
				t.Fatal("Send = nil, want an error")
			}
			if calls != 1 {
				t.Errorf("server was called %d times, want 1", calls)
			}
			if got := errors.Is(err, delivery.ErrRejected); got != test.rejected {
				t.Errorf("rejected = %v (%v), want %v", got, err, test.rejected)
			}
			var throttled *delivery.ThrottledError
			if errors.As(err, &throttled) != (test.throttled != 0) || (throttled != nil && throttled.RetryAfter != test.throttled) {
				t.Errorf("error = %v, want throttled %s", err, test.throttled)
			}
			for _, secret := range []string{"+905550000001", "secret text", server.URL} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error %q holds %q", err, secret)
				}
			}
		})
	}
}

func TestHTTPProviderReportsAnUnreachableServerWithoutItsAddress(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	_, err := delivery.NewHTTPProvider(url).Send(context.Background(), delivery.Message{ID: "key", Channel: delivery.ChannelSMS})
	if err == nil || errors.Is(err, delivery.ErrRejected) || strings.Contains(err.Error(), url) {
		t.Fatalf("Send = %v, want a retryable error without the address", err)
	}
}
