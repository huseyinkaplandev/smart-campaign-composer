package main

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/mockprovider"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestAPIProcessDeliversAnApprovedCampaignAndStops(t *testing.T) {
	database := storetest.NewDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := mockprovider.New(mockprovider.Config{}, slog.New(slog.DiscardHandler))
	server := httptest.NewServer(provider.Handler())
	defer server.Close()

	if _, err := database.Pool.Exec(ctx,
		`INSERT INTO users (first_name, last_name, city, phone, email, sms_opt_in, email_opt_in)
		 VALUES ('Ayşe', 'Kaya', 'Ankara', '+905550000001', 'ayse@example.com', true, true)`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	created, err := campaign.Create(ctx, database.Pool, "x")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	rule := []byte(`{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`)
	if err := campaign.SaveSegment(ctx, database.Pool, created.ID, campaign.Segment{Rule: rule}); err != nil {
		t.Fatalf("SaveSegment: %v", err)
	}
	if err := campaign.SaveContent(ctx, database.Pool, created.ID, content.Content{
		SMS:   content.SMS{Body: "Merhaba {{first_name}}"},
		Email: content.Email{Subject: "Konu", Preheader: "Ön", Body: "Gövde"},
	}); err != nil {
		t.Fatalf("SaveContent: %v", err)
	}
	if err := campaign.Approve(ctx, database.Pool, created.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	t.Setenv("LLM_MODE", "mock")
	t.Setenv("HTTP_ADDR", "127.0.0.1:0")
	t.Setenv("PROVIDER_URL", server.URL)
	stopped := make(chan error, 1)
	go func() { stopped <- runAPI(ctx, slog.New(slog.DiscardHandler), database.URL) }()

	deadline := time.Now().Add(15 * time.Second)
	for {
		found, err := campaign.GetDetail(context.Background(), database.Pool, created.ID)
		if err != nil {
			t.Fatalf("GetDetail: %v", err)
		}
		if found.Status == campaign.StatusCompleted {
			if *found.Delivery != (campaign.Delivery{
				SMS: campaign.ChannelCounts{Total: 1, Sent: 1}, Email: campaign.ChannelCounts{Total: 1, Sent: 1},
			}) {
				t.Fatalf("delivery = %+v", found.Delivery)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status = %q after 15s, want completed", found.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := len(provider.Received()); got != 2 {
		t.Errorf("provider received %d messages, want 2", got)
	}

	cancel()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("runAPI = %v, want nil after cancel", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("runAPI did not stop")
	}
}

func TestAPIProcessNeedsTheProvider(t *testing.T) {
	t.Setenv("LLM_MODE", "mock")
	t.Setenv("HTTP_ADDR", "127.0.0.1:0")
	for _, url := range []string{"", "mock-provider:8090", "ftp://provider"} {
		t.Setenv("PROVIDER_URL", url)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := runAPI(ctx, slog.New(slog.DiscardHandler), storetest.NewDB(t).URL); err == nil {
			t.Errorf("runAPI with PROVIDER_URL %q = nil, want an error", url)
		}
		cancel()
	}
}
