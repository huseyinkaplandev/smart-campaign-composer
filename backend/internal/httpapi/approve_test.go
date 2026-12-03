package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/campaign"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func approveCampaign(router http.Handler, id string) *httptest.ResponseRecorder {
	return sendRequest(router, http.MethodPost, "/api/campaigns/"+id+"/approve", "", nil)
}

func approveRouter(pool *pgxpool.Pool) http.Handler {
	return newContentRouter(pool, &fakeComposer{}, llm.ModeMock, nil)
}

// addRecipients inserts users in Ankara, the city of previousRule.
func addRecipients(t *testing.T, pool *pgxpool.Pool, firstName string, sms, email bool, count int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO users (first_name, last_name, city, phone, email, sms_opt_in, email_opt_in)
		 SELECT $1, 'B', 'Ankara', '+90555' || (1000000 + n), gen_random_uuid() || '@example.com', $2, $3
		 FROM generate_series(1, $4) n`, firstName, sms, email, count); err != nil {
		t.Fatalf("insert users: %v", err)
	}
}

func countMessages(t *testing.T, pool *pgxpool.Pool, id int64) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM messages WHERE campaign_id = $1`, id).Scan(&count); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	return count
}

func TestApproveMatchesTheContract(t *testing.T) {
	database := storetest.NewDB(t)
	addRecipients(t, database.Pool, "Ayşe", true, true, 2)
	addRecipients(t, database.Pool, "Ali", true, false, 1)
	id := inState(t, database.Pool, "content_ready", sampleBrief)
	router := approveRouter(database.Pool)

	recorder := approveCampaign(router, idText(id))
	if recorder.Code != http.StatusAccepted || recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, type %q: %s", recorder.Code, recorder.Header().Get("Content-Type"), recorder.Body)
	}
	if want := `{"campaign_id":` + idText(id) + `,"status":"sending"}`; !sameJSON(t, recorder.Body.String(), want) {
		t.Fatalf("body = %s, want %s", recorder.Body, want)
	}
	if got := countMessages(t, database.Pool, id); got != 5 {
		t.Fatalf("messages = %d, want 5", got)
	}
	requireError(t, approveCampaign(router, idText(id)), http.StatusConflict, "campaign_status_conflict")
	if got := countMessages(t, database.Pool, id); got != 5 {
		t.Fatalf("messages after the second approve = %d, want 5", got)
	}

	detail := getCampaign(router, idText(id))
	want := `{"sms":{"total":3,"queued":3,"sent":0,"failed":0},"email":{"total":2,"queued":2,"sent":0,"failed":0}}`
	if got := rawField(t, detail, "delivery"); !sameJSON(t, got, want) {
		t.Fatalf("delivery = %s, want %s", got, want)
	}
	if got := rawField(t, detail, "status"); got != `"sending"` {
		t.Fatalf("status = %s, want sending", got)
	}
}

func TestDeliveryAlwaysHasBothChannels(t *testing.T) {
	database := storetest.NewDB(t)
	addRecipients(t, database.Pool, "Ali", true, false, 2)
	id := inState(t, database.Pool, "content_ready", sampleBrief)
	router := approveRouter(database.Pool)
	if recorder := approveCampaign(router, idText(id)); recorder.Code != http.StatusAccepted {
		t.Fatalf("approve = %d: %s", recorder.Code, recorder.Body)
	}
	for _, status := range []string{"sending", "completed", "failed"} {
		if _, err := database.Pool.Exec(context.Background(), `UPDATE campaigns SET status = $2 WHERE id = $1`, id, status); err != nil {
			t.Fatalf("set status: %v", err)
		}
		want := `{"sms":{"total":2,"queued":2,"sent":0,"failed":0},"email":{"total":0,"queued":0,"sent":0,"failed":0}}`
		if got := rawField(t, getCampaign(router, idText(id)), "delivery"); !sameJSON(t, got, want) {
			t.Fatalf("delivery in %s = %s, want %s", status, got, want)
		}
	}
}

func TestApproveErrors(t *testing.T) {
	t.Run("unknown campaign", func(t *testing.T) {
		router := approveRouter(storetest.NewDB(t).Pool)
		for _, id := range []string{"1", "0", "-1", "x"} {
			requireError(t, approveCampaign(router, id), http.StatusNotFound, "campaign_not_found")
		}
	})
	for _, state := range []string{"draft", "audience_ready"} {
		t.Run(state, func(t *testing.T) {
			database := storetest.NewDB(t)
			addRecipients(t, database.Pool, "Ali", true, true, 1)
			id := inState(t, database.Pool, state, sampleBrief)
			requireError(t, approveCampaign(approveRouter(database.Pool), idText(id)),
				http.StatusConflict, "campaign_status_conflict")
			if got := readCampaignRow(t, database.Pool, id).Status; got != state {
				t.Errorf("status = %q, want %q", got, state)
			}
		})
	}
	t.Run("empty audience", func(t *testing.T) {
		database := storetest.NewDB(t)
		addRecipients(t, database.Pool, "Ali", false, false, 3)
		id := inState(t, database.Pool, "content_ready", sampleBrief)
		requireError(t, approveCampaign(approveRouter(database.Pool), idText(id)),
			http.StatusUnprocessableEntity, "audience_empty")
		requireNotApproved(t, database.Pool, id)
	})
	t.Run("overflow", func(t *testing.T) {
		database := storetest.NewDB(t)
		addRecipients(t, database.Pool, strings.Repeat("ş", 200), true, true, 3)
		addRecipients(t, database.Pool, "Ali", true, false, 2)
		id := inState(t, database.Pool, "content_ready", sampleBrief)
		setSMS(t, database.Pool, id, "Merhaba {{first_name}}")
		recorder := approveCampaign(approveRouter(database.Pool), idText(id))
		if recorder.Code != http.StatusUnprocessableEntity ||
			!sameJSON(t, recorder.Body.String(), `{"error":"recipient_overflow","overflow_count":3}`) {
			t.Fatalf("answer = %d %s, want 422 recipient_overflow with 3", recorder.Code, recorder.Body)
		}
		requireNotApproved(t, database.Pool, id)
	})
	t.Run("invalid stored content", func(t *testing.T) {
		database := storetest.NewDB(t)
		addRecipients(t, database.Pool, "Ali", true, true, 1)
		id := inState(t, database.Pool, "content_ready", sampleBrief)
		setSMS(t, database.Pool, id, "Merhaba {{secret_name}}")
		logger, capture := capturedLogger()
		router := newContentRouter(database.Pool, &fakeComposer{}, llm.ModeMock, logger)
		requireError(t, approveCampaign(router, idText(id)), http.StatusInternalServerError, "internal_error")
		requireNotApproved(t, database.Pool, id)
		if capture.String() == "" || strings.Contains(capture.String(), "secret_name") {
			t.Errorf("log = %q, want a line without the content", capture.String())
		}
	})
}

func setSMS(t *testing.T, pool *pgxpool.Pool, id int64, body string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE campaign_contents SET sms_body = $2 WHERE campaign_id = $1`, id, body); err != nil {
		t.Fatalf("set sms: %v", err)
	}
}

func requireNotApproved(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	if got := readCampaignRow(t, pool, id).Status; got != string(campaign.StatusContentReady) {
		t.Errorf("status = %q, want content_ready", got)
	}
	if got := countMessages(t, pool, id); got != 0 {
		t.Errorf("messages = %d, want 0", got)
	}
}

func TestConcurrentApproveRequestsLetOneThrough(t *testing.T) {
	database := storetest.NewDB(t)
	addRecipients(t, database.Pool, "Ayşe", true, true, 25)
	id := inState(t, database.Pool, "content_ready", sampleBrief)
	router := approveRouter(database.Pool)
	codes := make(map[int]int)
	var mutex sync.Mutex
	start := make(chan struct{})
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			<-start
			recorder := approveCampaign(router, idText(id))
			mutex.Lock()
			codes[recorder.Code]++
			mutex.Unlock()
		})
	}
	close(start)
	group.Wait()
	if codes[http.StatusAccepted] != 1 || codes[http.StatusConflict] != 1 {
		t.Fatalf("answers = %v, want one 202 and one 409", codes)
	}
	if got := countMessages(t, database.Pool, id); got != 50 {
		t.Fatalf("messages = %d, want 50", got)
	}
}

func TestApproveRouteAcceptsOnlyPost(t *testing.T) {
	router := approveRouter(storetest.NewDB(t).Pool)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		target := "/api/campaigns/" + strconv.Itoa(1) + "/approve"
		if got := sendRequest(router, method, target, "", nil).Code; got != http.StatusMethodNotAllowed {
			t.Errorf("%s = %d, want 405", method, got)
		}
	}
}
