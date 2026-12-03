package main

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/llm"
)

func TestLoadLLMConfigReadsTheMockDelay(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"empty", "", 0},
		{"one second", "1s", time.Second},
		{"zero", "0s", 0},
		{"milliseconds", "250ms", 250 * time.Millisecond},
		{"exactly the limit", "10s", 10 * time.Second},
		{"limit in milliseconds", "10000ms", 10 * time.Second},
		{"just under the limit", "9999ms", 9999 * time.Millisecond},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := loadLLMConfig(environment(map[string]string{"LLM_MOCK_DELAY": test.value}))
			if err != nil {
				t.Fatalf("loadLLMConfig: %v", err)
			}
			want := changed(func(c *llmConfig) { c.MockDelay = test.want })
			if got != want {
				t.Fatalf("config = %+v, want %+v", got, want)
			}
		})
	}
}

func TestLoadLLMConfigWithoutTheMockDelayHasNoDelay(t *testing.T) {
	got, err := loadLLMConfig(environment(nil))
	if err != nil {
		t.Fatalf("loadLLMConfig: %v", err)
	}
	if got.MockDelay != 0 {
		t.Fatalf("MockDelay = %v, want 0 when LLM_MOCK_DELAY is unset", got.MockDelay)
	}
}

func TestLoadLLMConfigRejectsInvalidMockDelays(t *testing.T) {
	tests := []struct {
		name  string
		value string
	}{
		{"just over the limit", "10001ms"},
		{"far over the limit", "1m"},
		{"negative", "-1ms"},
		{"no unit", "1"},
		{"text", "abc"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{"ANTHROPIC_API_KEY": apiKeyValue, "LLM_MOCK_DELAY": test.value}
			_, err := loadLLMConfig(environment(env))
			if err == nil {
				t.Fatalf("loadLLMConfig accepted LLM_MOCK_DELAY=%q", test.value)
			}
			if !strings.Contains(err.Error(), "LLM_MOCK_DELAY") {
				t.Fatalf("error %q does not mention LLM_MOCK_DELAY", err.Error())
			}
			if strings.Contains(err.Error(), apiKeyValue) {
				t.Fatalf("error %q holds the ANTHROPIC_API_KEY value", err.Error())
			}
		})
	}
}

func TestLoadLLMConfigReadsTheMockDelayThroughGetenv(t *testing.T) {
	var asked []string
	getenv := func(name string) string {
		asked = append(asked, name)
		return ""
	}
	if _, err := loadLLMConfig(getenv); err != nil {
		t.Fatalf("loadLLMConfig: %v", err)
	}
	if !slices.Contains(asked, "LLM_MOCK_DELAY") {
		t.Fatalf("loadLLMConfig never read LLM_MOCK_DELAY; read %v", asked)
	}
}

func TestNewLLMClientAppliesTheMockDelay(t *testing.T) {
	const delay = 30 * time.Millisecond
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, purpose := range []llm.Purpose{llm.PurposeContent, llm.PurposeSegment} {
		t.Run("purpose "+string(purpose), func(t *testing.T) {
			config := testLLMConfig("valid")
			config.MockDelay = delay
			client := newLLMClient(config, logger)

			started := time.Now()
			response, err := client.Complete(context.Background(), llm.Request{Purpose: purpose, Model: "test-model"})
			elapsed := time.Since(started)

			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			if response.StopReason != llm.StopEndTurn {
				t.Fatalf("stop reason = %q, want %q", response.StopReason, llm.StopEndTurn)
			}
			if elapsed < delay {
				t.Fatalf("Complete took %v, want at least the MockDelay %v", elapsed, delay)
			}
		})
	}
}

func TestNewLLMClientWithoutAMockDelayStillAnswers(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := newLLMClient(testLLMConfig("valid"), logger)
	response, err := client.Complete(context.Background(), llm.Request{Purpose: llm.PurposeContent, Model: "test-model"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if response.StopReason != llm.StopEndTurn || response.Model != "test-model" || response.Text == "" {
		t.Fatalf("response = %+v, want an end_turn answer for model test-model", response)
	}
}
