package main

import (
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
)

const apiKeyValue = "sk-ant-api03-SECRET-KEY-VALUE-4f2a"

func environment(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

// defaultConfig is the documented default; the numbers are written out on
// purpose (DECISIONS #58).
func defaultConfig() llmConfig {
	return llmConfig{
		Mode:         llm.ModeMock,
		MockScenario: mock.ScenarioValid,
		SegmentModel: "claude-haiku-5-5",
		ContentModel: "claude-haiku-5-5",
		RepairModel:  "claude-sonnet-5-5",
		MaxTokens:    4096,
		Timeout:      12 * time.Second,
		MaxRetries:   1,
	}
}

func changed(change func(*llmConfig)) llmConfig {
	config := defaultConfig()
	change(&config)
	return config
}

func TestLoadLLMConfigDefaults(t *testing.T) {
	got, err := loadLLMConfig(environment(nil))
	if err != nil {
		t.Fatalf("loadLLMConfig: %v", err)
	}
	want := defaultConfig()
	if got != want {
		t.Fatalf("config = %+v, want %+v", got, want)
	}

	explicitlyEmpty := map[string]string{
		"LLM_MODE": "", "LLM_MOCK_SCENARIO": "", "LLM_SEGMENT_MODEL": "", "LLM_MAX_TOKENS": "", "LLM_CONTENT_MODEL": "",
		"LLM_REPAIR_MODEL": "", "LLM_TIMEOUT": "", "LLM_MAX_RETRIES": "", "ANTHROPIC_API_KEY": "",
	}
	if got, err := loadLLMConfig(environment(explicitlyEmpty)); err != nil || got != want {
		t.Fatalf("config with empty variables = (%+v, %v), want the defaults", got, err)
	}
}

func TestLoadLLMConfigReadsExplicitValues(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want llmConfig
	}{
		{
			name: "every variable",
			env: map[string]string{
				"LLM_MODE": "mock", "LLM_MOCK_SCENARIO": "refusal",
				"LLM_SEGMENT_MODEL": "segment-model", "LLM_REPAIR_MODEL": "repair-model",
				"LLM_CONTENT_MODEL": "content-model",
				"LLM_MAX_TOKENS":    "2048", "LLM_TIMEOUT": "20s", "LLM_MAX_RETRIES": "0",
			},
			want: llmConfig{
				Mode: llm.ModeMock, MockScenario: mock.ScenarioRefusal,
				SegmentModel: "segment-model", RepairModel: "repair-model",
				ContentModel: "content-model", MaxTokens: 2048, Timeout: 20 * time.Second, MaxRetries: 0,
			},
		},
		{
			name: "claude mode with a key",
			env:  map[string]string{"LLM_MODE": "claude", "ANTHROPIC_API_KEY": apiKeyValue},
			want: changed(func(c *llmConfig) { c.Mode, c.APIKey = llm.ModeClaude, apiKeyValue }),
		},
		{
			name: "mock mode does not keep the key",
			env:  map[string]string{"LLM_MODE": "mock", "ANTHROPIC_API_KEY": apiKeyValue},
			want: defaultConfig(),
		},
		{
			name: "only the model",
			env:  map[string]string{"LLM_SEGMENT_MODEL": "some-model"},
			want: changed(func(c *llmConfig) { c.SegmentModel = "some-model" }),
		},
		{
			name: "smallest max tokens",
			env:  map[string]string{"LLM_MAX_TOKENS": "1"},
			want: changed(func(c *llmConfig) { c.MaxTokens = 1 }),
		},
		{
			name: "two calls of exactly the budget",
			env:  map[string]string{"LLM_TIMEOUT": "25s", "LLM_MAX_RETRIES": "0"},
			want: changed(func(c *llmConfig) { c.Timeout, c.MaxRetries = 25*time.Second, 0 }),
		},
	}
	for _, scenario := range []mock.Scenario{
		mock.ScenarioValid, mock.ScenarioMalformed, mock.ScenarioUnknownField, mock.ScenarioUnknownCity,
		mock.ScenarioLimitOverflow, mock.ScenarioRefusal, mock.ScenarioMaxTokens, mock.ScenarioTooVague,
	} {
		tests = append(tests, struct {
			name string
			env  map[string]string
			want llmConfig
		}{
			name: "scenario " + string(scenario),
			env:  map[string]string{"LLM_MOCK_SCENARIO": string(scenario)},
			want: changed(func(c *llmConfig) { c.MockScenario = scenario }),
		})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := loadLLMConfig(environment(test.env))
			if err != nil {
				t.Fatalf("loadLLMConfig: %v", err)
			}
			if got != test.want {
				t.Fatalf("config = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestLoadLLMConfigRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		wantMention string
	}{
		{"claude mode with an empty key", map[string]string{"LLM_MODE": "claude", "ANTHROPIC_API_KEY": ""}, "ANTHROPIC_API_KEY"},
		{"claude mode with a blank key", map[string]string{"LLM_MODE": "claude", "ANTHROPIC_API_KEY": " \t\n"}, "ANTHROPIC_API_KEY"},
		{"other mode", map[string]string{"LLM_MODE": "openai"}, "LLM_MODE"},
		{"unknown scenario", map[string]string{"LLM_MOCK_SCENARIO": "nope"}, "LLM_MOCK_SCENARIO"},
		{"scenario in the wrong case", map[string]string{"LLM_MOCK_SCENARIO": "VALID"}, "LLM_MOCK_SCENARIO"},
		{"max tokens is text", map[string]string{"LLM_MAX_TOKENS": "abc"}, "LLM_MAX_TOKENS"},
		{"max tokens is a fraction", map[string]string{"LLM_MAX_TOKENS": "1.5"}, "LLM_MAX_TOKENS"},
		{"max tokens is zero", map[string]string{"LLM_MAX_TOKENS": "0"}, "LLM_MAX_TOKENS"},
		{"max tokens is negative", map[string]string{"LLM_MAX_TOKENS": "-1"}, "LLM_MAX_TOKENS"},
		{"timeout without a unit", map[string]string{"LLM_TIMEOUT": "12"}, "LLM_TIMEOUT"},
		{"timeout is zero", map[string]string{"LLM_TIMEOUT": "0s"}, "LLM_TIMEOUT"},
		{"timeout is negative", map[string]string{"LLM_TIMEOUT": "-1s"}, "LLM_TIMEOUT"},
		{"max retries is text", map[string]string{"LLM_MAX_RETRIES": "one"}, "LLM_MAX_RETRIES"},
		{"max retries is negative", map[string]string{"LLM_MAX_RETRIES": "-1"}, "LLM_MAX_RETRIES"},
		{"max retries over the limit", map[string]string{"LLM_MAX_RETRIES": "11"}, "LLM_MAX_RETRIES"},
		{"two calls just over the budget", map[string]string{"LLM_TIMEOUT": "25001ms", "LLM_MAX_RETRIES": "0"}, "limit is 50s"},
		{"the SDK default of two retries", map[string]string{"LLM_MAX_RETRIES": "2"}, "limit is 50s"},
		{"over the budget in claude mode", map[string]string{"LLM_MODE": "claude", "LLM_TIMEOUT": "13s"}, "limit is 50s"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{"ANTHROPIC_API_KEY": apiKeyValue}
			for name, value := range test.env {
				env[name] = value
			}
			_, err := loadLLMConfig(environment(env))
			if err == nil {
				t.Fatal("loadLLMConfig accepted an invalid value")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(test.wantMention)) {
				t.Fatalf("error %q does not mention %q", err.Error(), test.wantMention)
			}
			if strings.Contains(err.Error(), apiKeyValue) {
				t.Fatalf("error %q holds the ANTHROPIC_API_KEY value", err.Error())
			}
		})
	}
}

func TestLoadLLMConfigReadsOnlyThroughGetenv(t *testing.T) {
	var asked []string
	getenv := func(name string) string {
		asked = append(asked, name)
		return ""
	}
	if _, err := loadLLMConfig(getenv); err != nil {
		t.Fatalf("loadLLMConfig: %v", err)
	}
	for _, name := range []string{"LLM_MODE", "LLM_MOCK_SCENARIO", "LLM_SEGMENT_MODEL", "LLM_REPAIR_MODEL", "LLM_MAX_TOKENS", "LLM_TIMEOUT", "LLM_MAX_RETRIES"} {
		found := false
		for _, candidate := range asked {
			found = found || candidate == name
		}
		if !found {
			t.Errorf("loadLLMConfig never read %s; read %v", name, asked)
		}
	}
}
