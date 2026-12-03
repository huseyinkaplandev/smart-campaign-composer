package main

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/claude"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segmentgen"
	"smart-campaign-composer/backend/internal/store/storetest"
)

// LLM_MODE=claude without a key fails; it never falls back to the mock.
func TestSecurityGateClaudeModeNeedsAKey(t *testing.T) {
	for name, key := range map[string]string{"unset": "", "spaces": "   ", "line break": "\n"} {
		t.Run(name, func(t *testing.T) {
			config, err := loadLLMConfig(environment(map[string]string{"LLM_MODE": "claude", "ANTHROPIC_API_KEY": key}))
			if err == nil {
				t.Fatalf("loadLLMConfig accepted an empty key and chose mode %q", config.Mode)
			}
			if !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
				t.Fatalf("error %q does not name ANTHROPIC_API_KEY", err)
			}
			if config != (llmConfig{}) {
				t.Fatalf("config = %+v, want none", config)
			}
		})
	}

	config, err := loadLLMConfig(environment(map[string]string{"LLM_MODE": "claude", "ANTHROPIC_API_KEY": apiKeyValue}))
	if err != nil {
		t.Fatalf("control: loadLLMConfig with a key: %v", err)
	}
	if _, isClaude := newLLMClient(config, nil).(*claude.Client); !isClaude || config.Mode != llm.ModeClaude {
		t.Fatalf("control: mode %q builds %T, want *claude.Client", config.Mode, newLLMClient(config, nil))
	}
}

// The budget of one Generate call must stay below the handler limit, and the
// default numbers below the budget.
func TestSecurityGateDefaultBudgetFitsTheHandler(t *testing.T) {
	config, err := loadLLMConfig(environment(nil))
	if err != nil {
		t.Fatalf("loadLLMConfig: %v", err)
	}
	worst := segmentgen.MaxCalls * config.claudeConfig().WorstCase()
	if worst > segmentgen.Budget || segmentgen.Budget >= handlerLimit {
		t.Fatalf("worst case %s, budget %s, handler limit %s", worst, segmentgen.Budget, handlerLimit)
	}
}

// With the real adapter wired in, the mock scenario header changes nothing:
// the request bytes sent to the API are the same with and without it.
func TestSecurityGateClaudeWiringIgnoresTheMockScenarioHeader(t *testing.T) {
	valid := attemptPlan{
		status: http.StatusOK,
		text:   `{"outcome":"rule","rule":{"all":[{"attribute":"city","op":"eq","value":"İstanbul"}]},"unsupported_criteria":[]}`,
	}
	database := storetest.NewDB(t)
	if _, err := database.Pool.Exec(t.Context(),
		`INSERT INTO users (first_name, last_name, city) VALUES ('Test', 'User', 'İstanbul')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	transport := &fakeTransport{plans: []attemptPlan{valid, valid, valid}}
	handler := claudeHandler(t, database.Pool, transport)
	target := "/api/campaigns/" + strconv.FormatInt(createCampaign(t, handler), 10) + "/segment"

	headers := []map[string]string{
		nil, {"X-LLM-Mock-Scenario": string(mock.ScenarioMalformed)}, {"X-LLM-Mock-Scenario": "no_such_scenario"},
	}
	for index, header := range headers {
		if recorder := post(handler, target, "", header); recorder.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200; body %s", index, recorder.Code, recorder.Body.String())
		}
	}
	if len(transport.bodies) != len(headers) {
		t.Fatalf("the API got %d requests, want %d", len(transport.bodies), len(headers))
	}
	for index, body := range transport.bodies {
		if !bytes.Equal(body, transport.bodies[0]) {
			t.Errorf("request %d differs from the one without the header", index)
		}
	}
}
