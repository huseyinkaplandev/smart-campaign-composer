package main

import (
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
)

const apiKeyValue = "sk-ant-api03-SECRET-KEY-VALUE-4f2a"

func environment(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestLoadLLMConfigDefaults(t *testing.T) {
	got, err := loadLLMConfig(environment(nil))
	if err != nil {
		t.Fatalf("loadLLMConfig: %v", err)
	}
	want := llmConfig{
		Mode:         llm.ModeMock,
		MockScenario: mock.ScenarioValid,
		SegmentModel: "claude-haiku-5-5",
		MaxTokens:    4096,
	}
	if got != want {
		t.Fatalf("config = %+v, want %+v", got, want)
	}

	explicitlyEmpty := map[string]string{
		"LLM_MODE": "", "LLM_MOCK_SCENARIO": "", "LLM_SEGMENT_MODEL": "", "LLM_MAX_TOKENS": "",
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
				"LLM_SEGMENT_MODEL": "claude-sonnet-5-5", "LLM_MAX_TOKENS": "2048",
			},
			want: llmConfig{Mode: llm.ModeMock, MockScenario: mock.ScenarioRefusal, SegmentModel: "claude-sonnet-5-5", MaxTokens: 2048},
		},
		{
			name: "only the model",
			env:  map[string]string{"LLM_SEGMENT_MODEL": "some-model"},
			want: llmConfig{Mode: llm.ModeMock, MockScenario: mock.ScenarioValid, SegmentModel: "some-model", MaxTokens: 4096},
		},
		{
			name: "smallest max tokens",
			env:  map[string]string{"LLM_MAX_TOKENS": "1"},
			want: llmConfig{Mode: llm.ModeMock, MockScenario: mock.ScenarioValid, SegmentModel: "claude-haiku-5-5", MaxTokens: 1},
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
			want: llmConfig{Mode: llm.ModeMock, MockScenario: scenario, SegmentModel: "claude-haiku-5-5", MaxTokens: 4096},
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
		{"claude mode arrives in part 2", map[string]string{"LLM_MODE": "claude"}, "part 2"},
		{"claude mode with a key", map[string]string{"LLM_MODE": "claude", "ANTHROPIC_API_KEY": apiKeyValue}, "part 2"},
		{"other mode", map[string]string{"LLM_MODE": "openai"}, "LLM_MODE"},
		{"unknown scenario", map[string]string{"LLM_MOCK_SCENARIO": "nope"}, "LLM_MOCK_SCENARIO"},
		{"scenario in the wrong case", map[string]string{"LLM_MOCK_SCENARIO": "VALID"}, "LLM_MOCK_SCENARIO"},
		{"max tokens is text", map[string]string{"LLM_MAX_TOKENS": "abc"}, "LLM_MAX_TOKENS"},
		{"max tokens is a fraction", map[string]string{"LLM_MAX_TOKENS": "1.5"}, "LLM_MAX_TOKENS"},
		{"max tokens is zero", map[string]string{"LLM_MAX_TOKENS": "0"}, "LLM_MAX_TOKENS"},
		{"max tokens is negative", map[string]string{"LLM_MAX_TOKENS": "-1"}, "LLM_MAX_TOKENS"},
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
	for _, name := range []string{"LLM_MODE", "LLM_MOCK_SCENARIO", "LLM_SEGMENT_MODEL", "LLM_MAX_TOKENS"} {
		found := false
		for _, candidate := range asked {
			found = found || candidate == name
		}
		if !found {
			t.Errorf("loadLLMConfig never read %s; read %v", name, asked)
		}
	}
}
