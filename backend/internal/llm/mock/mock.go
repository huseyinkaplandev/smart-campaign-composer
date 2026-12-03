// Package mock implements llm.Client without any network call.
package mock

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"smart-campaign-composer/backend/internal/llm"
)

// Scenario names one canned model behavior.
type Scenario string

const (
	ScenarioValid         Scenario = "valid"
	ScenarioMalformed     Scenario = "malformed"
	ScenarioUnknownField  Scenario = "unknown_field"
	ScenarioUnknownCity   Scenario = "unknown_city"
	ScenarioLimitOverflow Scenario = "limit_overflow"
	ScenarioRefusal       Scenario = "refusal"
	ScenarioMaxTokens     Scenario = "max_tokens"
	ScenarioTooVague      Scenario = "too_vague"

	ScenarioContentTooLong      Scenario = "content_too_long"
	ScenarioEmptyField          Scenario = "empty_field"
	ScenarioUnknownVariable     Scenario = "unknown_variable"
	ScenarioUnfilledPlaceholder Scenario = "unfilled_placeholder"
	ScenarioInventedLink        Scenario = "invented_link"
)

const (
	sampleRule = `{"all":[{"attribute":"city","op":"eq","value":"İstanbul"},` +
		`{"event":"add_to_cart","op":"occurred_without_later","later_event":"purchase","within_days":30}]}`

	unknownFieldRule  = `{"all":[{"attribute":"loyalty_tier","op":"eq","value":"gold"}]}`
	unknownCityRule   = `{"all":[{"attribute":"city","op":"eq","value":"Atlantis"}]}`
	limitOverflowRule = `{"all":[{"event":"purchase","op":"occurred","within_days":3650}]}`

	sampleSMS     = "Merhaba {{first_name}}, sepetinizdeki ürünler sizi bekliyor. Alışverişinizi tamamlamak için sepetinize göz atın."
	sampleSubject = "{{first_name}}, sepetinizde ürünler kaldı"
	sampleBody    = `Merhaba {{first_name}},\n\nSepetinize eklediğiniz ürünler hâlâ sizi bekliyor.` +
		` Alışverişinizi dilediğiniz zaman tamamlayabilirsiniz.\n\nİyi alışverişler.`
)

// A scenario that only one map has plays ScenarioValid for the other purpose.
var responses = map[Scenario]llm.Response{
	ScenarioValid:         {Text: ruleProposal(sampleRule), StopReason: llm.StopEndTurn},
	ScenarioMalformed:     {Text: `{"outcome":"rule","rule":{"all":[`, StopReason: llm.StopEndTurn},
	ScenarioUnknownField:  {Text: ruleProposal(unknownFieldRule), StopReason: llm.StopEndTurn},
	ScenarioUnknownCity:   {Text: ruleProposal(unknownCityRule), StopReason: llm.StopEndTurn},
	ScenarioLimitOverflow: {Text: ruleProposal(limitOverflowRule), StopReason: llm.StopEndTurn},
	ScenarioRefusal:       {StopReason: llm.StopRefusal},
	ScenarioMaxTokens:     {Text: `{"outcome":"rule","rule":{"all":[`, StopReason: llm.StopMaxTokens},
	ScenarioTooVague: {
		Text:       `{"outcome":"too_vague","rule":null,"unsupported_criteria":["sadık müşteriler"]}`,
		StopReason: llm.StopEndTurn,
	},
}

// contentVariants are the answers ScenarioValid rotates through, so that
// generating again changes the text.
var contentVariants = []string{
	contentAnswer(sampleSMS, sampleSubject, sampleBody),
	contentAnswer(
		"{{first_name}}, seçtiğiniz ürünler hâlâ sepetinizde. Kaldığınız yerden devam edebilirsiniz.",
		"Sepetiniz hazır, {{first_name}}",
		`Merhaba {{first_name}},\n\nSeçtiğiniz ürünleri sepetinizde sakladık.`+
			` Kaldığınız yerden devam edip siparişinizi birkaç adımda verebilirsiniz.\n\nSevgiler.`,
	),
	contentAnswer(
		"Sepetinizi unutmadık {{first_name}}. Beğendiğiniz ürünlere yeniden bakmak ister misiniz?",
		"Beğendiğiniz ürünler burada, {{first_name}}",
		`Merhaba {{first_name}},\n\nGeçtiğimiz günlerde sepetinize ürün eklemiştiniz.`+
			` Yeniden göz atmak isterseniz sepetiniz sizi bekliyor.\n\nGörüşmek üzere.`,
	),
}

var contentResponses = map[Scenario]llm.Response{
	ScenarioValid:     {Text: contentVariants[0], StopReason: llm.StopEndTurn},
	ScenarioMalformed: {Text: `{"sms":{"body":`, StopReason: llm.StopEndTurn},
	ScenarioRefusal:   {StopReason: llm.StopRefusal},
	ScenarioMaxTokens: {Text: `{"sms":{"body":"Merh`, StopReason: llm.StopMaxTokens},
	ScenarioContentTooLong: {
		Text: contentAnswer(strings.Repeat("Sepetiniz bekliyor. ", 10), sampleSubject, sampleBody), StopReason: llm.StopEndTurn,
	},
	ScenarioEmptyField: {Text: contentAnswer(sampleSMS, "", sampleBody), StopReason: llm.StopEndTurn},
	ScenarioUnknownVariable: {
		Text: contentAnswer("Merhaba {{phone}}, sepetiniz bekliyor.", sampleSubject, sampleBody), StopReason: llm.StopEndTurn,
	},
	ScenarioUnfilledPlaceholder: {
		Text: contentAnswer(sampleSMS, sampleSubject, "Merhaba [MÜŞTERİ ADI], sepetiniz bekliyor."), StopReason: llm.StopEndTurn,
	},
	ScenarioInventedLink: {
		Text: contentAnswer(sampleSMS, sampleSubject, "Sepetiniz: https://kampanya.example.com/sepet"), StopReason: llm.StopEndTurn,
	},
}

// contentAnswer takes texts that are already escaped for a JSON string.
func contentAnswer(smsBody, subject, emailBody string) string {
	return `{"sms":{"body":"` + smsBody + `"},"email":{"subject":"` + subject +
		`","preheader":"Seçtiğiniz ürünler hâlâ sepetinizde.","body":"` + emailBody + `"}}`
}

func ruleProposal(rule string) string {
	return `{"outcome":"rule","rule":` + rule + `,"unsupported_criteria":[]}`
}

type scenarioKey struct{}

// ErrUnknownScenario means the name is not one of the scenarios.
var ErrUnknownScenario = errors.New("mock: unknown scenario")

// ParseScenario returns the scenario with the given name. An empty name is
// unknown.
func ParseScenario(name string) (Scenario, error) {
	scenario := Scenario(name)
	if !known(scenario) {
		return "", ErrUnknownScenario
	}
	return scenario, nil
}

func known(scenario Scenario) bool {
	_, segmentScenario := responses[scenario]
	_, contentScenario := contentResponses[scenario]
	return segmentScenario || contentScenario
}

// WithScenario overrides the client's default scenario for one request.
func WithScenario(ctx context.Context, scenario Scenario) context.Context {
	return context.WithValue(ctx, scenarioKey{}, scenario)
}

// ScenarioFromContext returns the override set by WithScenario.
func ScenarioFromContext(ctx context.Context) (Scenario, bool) {
	scenario, ok := ctx.Value(scenarioKey{}).(Scenario)
	return scenario, ok
}

// Client plays one scenario per call.
type Client struct {
	scenario     Scenario
	delay        time.Duration
	contentCalls atomic.Uint64
}

// Option changes how a Client answers.
type Option func(*Client)

// WithDelay makes every call wait before it answers.
func WithDelay(delay time.Duration) Option {
	return func(client *Client) { client.delay = delay }
}

// New returns a client that plays scenario unless the context overrides it.
func New(scenario Scenario, options ...Option) *Client {
	client := &Client{scenario: scenario}
	for _, option := range options {
		option(client)
	}
	return client
}

// Complete implements llm.Client.
func (c *Client) Complete(ctx context.Context, request llm.Request) (llm.Response, error) {
	if err := ctx.Err(); err != nil {
		return llm.Response{}, err
	}
	scenario := c.scenario
	if override, ok := ScenarioFromContext(ctx); ok {
		scenario = override
	}
	if !known(scenario) {
		return llm.Response{}, ErrUnknownScenario
	}
	if err := c.wait(ctx); err != nil {
		return llm.Response{}, err
	}
	isContent := request.Purpose == llm.PurposeContent
	answers := responses
	if isContent {
		answers = contentResponses
	}
	response, own := answers[scenario]
	if !own {
		response = answers[ScenarioValid]
	}
	if isContent && (!own || scenario == ScenarioValid) {
		call := c.contentCalls.Add(1) - 1
		response.Text = contentVariants[call%uint64(len(contentVariants))]
	}
	response.Model = request.Model
	return response, nil
}

func (c *Client) wait(ctx context.Context) error {
	if c.delay <= 0 {
		return nil
	}
	timer := time.NewTimer(c.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ScriptedResponse is one scripted answer: Err is returned when it is not nil.
type ScriptedResponse struct {
	Response llm.Response
	Err      error
}

// ScriptedClient plays its responses in order and records every request.
type ScriptedClient struct {
	mutex     sync.Mutex
	responses []ScriptedResponse
	requests  []llm.Request
	contexts  []context.Context
}

// Scripted returns a client that answers with responses in order and fails
// when they run out.
func Scripted(responses ...ScriptedResponse) *ScriptedClient {
	return &ScriptedClient{responses: responses}
}

// Complete implements llm.Client.
func (c *ScriptedClient) Complete(ctx context.Context, request llm.Request) (llm.Response, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	call := len(c.requests)
	c.requests = append(c.requests, request)
	c.contexts = append(c.contexts, ctx)
	if call >= len(c.responses) {
		return llm.Response{}, errors.New("mock: no scripted response left")
	}
	return c.responses[call].Response, c.responses[call].Err
}

// Requests returns a copy of the requests received so far.
func (c *ScriptedClient) Requests() []llm.Request {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return slices.Clone(c.requests)
}

// Contexts returns the contexts of the requests received so far.
func (c *ScriptedClient) Contexts() []context.Context {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return slices.Clone(c.contexts)
}
