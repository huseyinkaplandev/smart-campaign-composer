package main

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"smart-campaign-composer/backend/internal/contentgen"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/claude"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segmentgen"
)

// All attempts of both calls must fit in segmentgen.Budget, which
// contentgen.Budget equals (DECISIONS #58).
const (
	defaultSegmentModel       = "claude-haiku-5-5"
	defaultContentModel       = "claude-haiku-5-5"
	defaultRepairModel        = "claude-sonnet-5-5"
	defaultMaxTokens    int64 = 4096
	defaultTimeout            = 12 * time.Second
	defaultMaxRetries         = 1
	maxMaxRetries             = 10
	maxMockDelay              = 10 * time.Second
)

type llmConfig struct {
	Mode         llm.Mode
	MockScenario mock.Scenario
	MockDelay    time.Duration
	APIKey       claude.APIKey
	SegmentModel string
	ContentModel string
	RepairModel  string
	MaxTokens    int64
	Timeout      time.Duration
	MaxRetries   int
}

func (c llmConfig) claudeConfig() claude.Config {
	return claude.Config{APIKey: c.APIKey, Timeout: c.Timeout, MaxRetries: c.MaxRetries}
}

func (c llmConfig) segmentConfig() segmentgen.Config {
	return segmentgen.Config{Model: c.SegmentModel, RepairModel: c.RepairModel, MaxTokens: c.MaxTokens}
}

func (c llmConfig) contentConfig() contentgen.Config {
	return contentgen.Config{Model: c.ContentModel, RepairModel: c.RepairModel, MaxTokens: c.MaxTokens}
}

func newLLMClient(config llmConfig, logger *slog.Logger) llm.Client {
	if config.Mode == llm.ModeClaude {
		return claude.New(config.claudeConfig(), logger)
	}
	return mock.New(config.MockScenario, mock.WithDelay(config.MockDelay))
}

// loadLLMConfig reads the LLM_* variables through getenv.
func loadLLMConfig(getenv func(string) string) (llmConfig, error) {
	config := llmConfig{
		Mode:         llm.ModeMock,
		MockScenario: mock.ScenarioValid,
		SegmentModel: defaultSegmentModel,
		ContentModel: defaultContentModel,
		RepairModel:  defaultRepairModel,
		MaxTokens:    defaultMaxTokens,
		Timeout:      defaultTimeout,
		MaxRetries:   defaultMaxRetries,
	}

	switch mode := llm.Mode(getenv("LLM_MODE")); mode {
	case "", llm.ModeMock:
	case llm.ModeClaude:
		key := getenv("ANTHROPIC_API_KEY")
		if strings.TrimSpace(key) == "" {
			return llmConfig{}, errors.New("LLM_MODE=claude needs ANTHROPIC_API_KEY, which is empty")
		}
		config.Mode = llm.ModeClaude
		config.APIKey = claude.APIKey(key)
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
	if text := getenv("LLM_MOCK_DELAY"); text != "" {
		delay, err := time.ParseDuration(text)
		if err != nil || delay < 0 || delay > maxMockDelay {
			return llmConfig{}, fmt.Errorf("LLM_MOCK_DELAY must be a duration from 0s to %s", maxMockDelay)
		}
		config.MockDelay = delay
	}
	if model := getenv("LLM_SEGMENT_MODEL"); model != "" {
		config.SegmentModel = model
	}
	if model := getenv("LLM_CONTENT_MODEL"); model != "" {
		config.ContentModel = model
	}
	if model := getenv("LLM_REPAIR_MODEL"); model != "" {
		config.RepairModel = model
	}
	if text := getenv("LLM_MAX_TOKENS"); text != "" {
		maxTokens, err := strconv.ParseInt(text, 10, 64)
		if err != nil || maxTokens <= 0 {
			return llmConfig{}, errors.New("LLM_MAX_TOKENS must be a positive whole number")
		}
		config.MaxTokens = maxTokens
	}
	if text := getenv("LLM_TIMEOUT"); text != "" {
		timeout, err := time.ParseDuration(text)
		if err != nil || timeout <= 0 {
			return llmConfig{}, errors.New("LLM_TIMEOUT must be a positive duration such as 12s")
		}
		config.Timeout = timeout
	}
	if text := getenv("LLM_MAX_RETRIES"); text != "" {
		retries, err := strconv.Atoi(text)
		if err != nil || retries < 0 || retries > maxMaxRetries {
			return llmConfig{}, fmt.Errorf("LLM_MAX_RETRIES must be a whole number from 0 to %d", maxMaxRetries)
		}
		config.MaxRetries = retries
	}
	if worst := segmentgen.MaxCalls * config.claudeConfig().WorstCase(); worst > segmentgen.Budget {
		return llmConfig{}, fmt.Errorf("LLM_TIMEOUT and LLM_MAX_RETRIES allow %s for %d calls, the limit is %s",
			worst, segmentgen.MaxCalls, segmentgen.Budget)
	}
	return config, nil
}
