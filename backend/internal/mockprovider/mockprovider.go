// Package mockprovider is a fake SMS and email provider. It fails and delays at
// configured rates and accepts every idempotency key once.
package mockprovider

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"
)

// Config holds the behavior of the fake provider.
type Config struct {
	// ErrorRate is the share of calls answered with 503, from 0 to 1. Half of
	// them accept the message before the answer is lost.
	ErrorRate float64
	// Latency is added to every send call.
	Latency time.Duration
}

// Received is a message the provider accepted.
type Received struct {
	IdempotencyKey string `json:"idempotency_key"`
	Channel        string `json:"channel"`
	To             string `json:"to"`
	MessageID      string `json:"message_id"`
	// Calls counts the calls with this key, repeated ones included.
	Calls int `json:"calls"`
}

const maxRequestBytes = 64 << 10

// Server is the fake provider. It remembers keys in memory only, so a restart
// forgets them.
type Server struct {
	config Config
	logger *slog.Logger

	mutex    sync.Mutex
	received []Received
	byKey    map[string]int
}

// New returns a fake provider that received nothing yet.
func New(config Config, logger *slog.Logger) *Server {
	return &Server{config: config, logger: logger, byKey: map[string]int{}}
}

// Handler returns the routes of the fake provider.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /received", func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusOK, s.Received())
	})
	mux.HandleFunc("POST /sms", func(writer http.ResponseWriter, request *http.Request) { s.send(writer, request, "sms") })
	mux.HandleFunc("POST /email", func(writer http.ResponseWriter, request *http.Request) { s.send(writer, request, "email") })
	return mux
}

// Received returns the accepted messages in order.
func (s *Server) Received() []Received {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return append([]Received{}, s.received...)
}

func (s *Server) send(writer http.ResponseWriter, request *http.Request, channel string) {
	key := request.Header.Get("Idempotency-Key")
	var message struct {
		To      string `json:"to"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	err := json.NewDecoder(http.MaxBytesReader(writer, request.Body, maxRequestBytes)).Decode(&message)
	if err != nil || key == "" || message.To == "" || message.Body == "" || (channel == "email" && message.Subject == "") {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	time.Sleep(s.config.Latency)

	fails := rand.Float64() < s.config.ErrorRate
	if fails && rand.IntN(2) == 0 {
		writeJSON(writer, http.StatusServiceUnavailable, map[string]string{"error": "unavailable"})
		return
	}
	messageID, repeated := s.accept(key, channel, message.To)
	s.logger.Info("message", "channel", channel, "key", key, "repeated", repeated, "answer_lost", fails)
	if fails {
		writeJSON(writer, http.StatusServiceUnavailable, map[string]string{"error": "answer_lost"})
		return
	}
	writeJSON(writer, http.StatusOK, map[string]string{"message_id": messageID})
}

func (s *Server) accept(key, channel, to string) (messageID string, repeated bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if index, known := s.byKey[key]; known {
		s.received[index].Calls++
		return s.received[index].MessageID, true
	}
	messageID = fmt.Sprintf("mock-%d", len(s.received)+1)
	s.byKey[key] = len(s.received)
	s.received = append(s.received, Received{IdempotencyKey: key, Channel: channel, To: to, MessageID: messageID, Calls: 1})
	return messageID, false
}

func writeJSON(writer http.ResponseWriter, status int, body any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(body)
}
