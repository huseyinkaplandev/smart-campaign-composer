package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestGetModeReportsTheLLMMode(t *testing.T) {
	database := storetest.NewDB(t)
	tests := []struct {
		mode llm.Mode
		want string
	}{
		{llm.ModeMock, "mock"},
		{llm.ModeClaude, "claude"},
	}
	for _, test := range tests {
		t.Run(test.want, func(t *testing.T) {
			router := newTestRouter(database.Pool, &fakeSegmenter{}, test.mode, discardLogger())

			recorder := sendRequest(router, http.MethodGet, "/api/mode", "", nil)

			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
			}
			if got := recorder.Header().Get("Content-Type"); got != "application/json" {
				t.Fatalf("Content-Type = %q, want application/json", got)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(recorder.Body.Bytes(), &fields); err != nil {
				t.Fatalf("body %q is not a JSON object: %v", recorder.Body.String(), err)
			}
			keys := make([]string, 0, len(fields))
			for key := range fields {
				keys = append(keys, key)
			}
			if !slices.Equal(keys, []string{"llm_mode"}) {
				t.Fatalf("body keys = %v, want exactly [llm_mode]; body %s", keys, recorder.Body.String())
			}
			var got string
			if err := json.Unmarshal(fields["llm_mode"], &got); err != nil {
				t.Fatalf("llm_mode %s is not a string: %v", fields["llm_mode"], err)
			}
			if got != test.want {
				t.Fatalf("llm_mode = %q, want %q", got, test.want)
			}
		})
	}
}

func TestModeAcceptsOnlyGet(t *testing.T) {
	database := storetest.NewDB(t)
	router := newTestRouter(database.Pool, &fakeSegmenter{}, llm.ModeMock, discardLogger())
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			recorder := sendRequest(router, method, "/api/mode", "", nil)
			if recorder.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want 405; body %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}
