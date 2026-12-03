package main

import (
	"errors"
	"fmt"
	"strconv"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
)

const (
	defaultSegmentModel       = "claude-haiku-5-5"
	defaultMaxTokens    int64 = 4096
)

type llmConfig struct {
	Mode         llm.Mode
	MockScenario mock.Scenario
	SegmentModel string
	MaxTokens    int64
}

// loadLLMConfig reads the LLM_* variables through getenv.
func loadLLMConfig(getenv func(string) string) (llmConfig, error) {
	config := llmConfig{
		Mode:         llm.ModeMock,
		MockScenario: mock.ScenarioValid,
		SegmentModel: defaultSegmentModel,
		MaxTokens:    defaultMaxTokens,
	}

	switch mode := llm.Mode(getenv("LLM_MODE")); mode {
	case "", llm.ModeMock:
	case llm.ModeClaude:
		return llmConfig{}, errors.New("LLM_MODE=claude is not available yet; it arrives with D3 part 2")
	default:
		return llmConfig{}, errors.New("LLM_MODE must be mock or claude")
	}
	if name := getenv("LLM_MOCK_SCENARIO"); name != "" {
		scenario, err := mock.ParseScenario(name)
		if err != nil {
			return llmConfig{}, fmt.Errorf("LLM_MOCK_SCENARIO: %w", err)
		}
		config.MockScenario = scenario
	}
	if model := getenv("LLM_SEGMENT_MODEL"); model != "" {
		config.SegmentModel = model
	}
	if text := getenv("LLM_MAX_TOKENS"); text != "" {
		maxTokens, err := strconv.ParseInt(text, 10, 64)
		if err != nil || maxTokens <= 0 {
			return llmConfig{}, errors.New("LLM_MAX_TOKENS must be a positive whole number")
		}
		config.MaxTokens = maxTokens
	}
	return config, nil
}
