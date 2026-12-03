package claude

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/llm"
)

// testKey is not a real key.
const testKey = "sk-ant-test-KEY-MARKER-b81e"

const briefMarker = "BRIEF-MARKER-19cd"

type recordedRequest struct {
	method string
	path   string
	header http.Header
	body   []byte
}

// fakeAPI records requests and answers each with the next handler; the last
// handler repeats.
type fakeAPI struct {
	mutex    sync.Mutex
	requests []recordedRequest
	server   *httptest.Server
}

func newFakeAPI(t *testing.T, handlers ...http.HandlerFunc) *fakeAPI {
	t.Helper()
	fake := &fakeAPI{}
	fake.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		fake.mutex.Lock()
		index := len(fake.requests)
		fake.requests = append(fake.requests, recordedRequest{request.Method, request.URL.Path, request.Header.Clone(), body})
		fake.mutex.Unlock()
		handlers[min(index, len(handlers)-1)](writer, request)
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeAPI) recorded() []recordedRequest {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return append([]recordedRequest(nil), f.requests...)
}

func (f *fakeAPI) config() Config {
	return Config{APIKey: testKey, Timeout: 5 * time.Second, MaxRetries: 1, BaseURL: f.server.URL}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "handwritten-"+name+".json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var marker struct {
		Fixture string `json:"_fixture"`
	}
	if err := json.Unmarshal(content, &marker); err != nil || marker.Fixture != "handwritten" {
		t.Fatalf("fixture %s is not marked as handwritten (%v)", name, err)
	}
	return content
}

func respond(t *testing.T, status int, fixtureName string) http.HandlerFunc {
	t.Helper()
	body := fixture(t, fixtureName)
	return func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Retry-After-Ms", "1")
		writer.WriteHeader(status)
		_, _ = writer.Write(body)
	}
}

// hang answers only when the client gives up.
func hang(_ http.ResponseWriter, request *http.Request) {
	<-request.Context().Done()
}

func sampleRequest() llm.Request {
	return llm.Request{
		Model:  "claude-haiku-5-5",
		System: "system prompt",
		User:   "<brief>\n" + briefMarker + "\n</brief>",
		Schema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"outcome"}, "properties": map[string]any{"outcome": map[string]any{"type": "string"}},
		},
		MaxTokens:       4096,
		Effort:          "low",
		DisableThinking: true,
	}
}
