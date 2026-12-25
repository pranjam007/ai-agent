package agent

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/genai"
)

const (
	DefaultMaxSteps = 10
)

// ModelClient abstracts Gemini content generation so the agent loop can be unit-tested
// with mocks as well as run against the live Gemini API.
type ModelClient interface {
	GenerateContent(ctx context.Context, model string, contents []*genai.Content, config *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error)
}

type genaiClientAdapter struct {
	client *genai.Client
}

func (a *genaiClientAdapter) GenerateContent(ctx context.Context, model string, contents []*genai.Content, config *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	return a.client.Models.GenerateContent(ctx, model, contents, config)
}

// Config configures an Agent instance.
type Config struct {
	Model        string
	SystemPrompt string
	MaxSteps     int
	Registry     *Registry
	OnToolCall   func(name string, args map[string]any)
	OnToolResult func(name string, result map[string]any, err error)
}

// Agent maintains multi-turn conversation state and executes the tool-calling loop.
type Agent struct {
	client       ModelClient
	model        string
	systemPrompt string
	maxSteps     int
	registry     *Registry
	onToolCall   func(name string, args map[string]any)
	onToolResult func(name string, result map[string]any, err error)
	history      []*genai.Content
}

// New creates an Agent backed by the official Google GenAI SDK client.
func New(client *genai.Client, cfg Config) (*Agent, error) {
	if client == nil {
		return nil, fmt.Errorf("genai client is required")
	}
	return NewWithModelClient(&genaiClientAdapter{client: client}, cfg)
}

// NewWithModelClient creates an Agent with a custom ModelClient implementation.
func NewWithModelClient(client ModelClient, cfg Config) (*Agent, error) {
	if client == nil {
		return nil, fmt.Errorf("model client is required")
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, fmt.Errorf("model is required: specify a Gemini model via GEMINI_MODEL or Config.Model")
	}
	maxSteps := cfg.MaxSteps
	if maxSteps <= 0 {
		maxSteps = DefaultMaxSteps
	}
	reg := cfg.Registry
	if reg == nil {
		reg = NewRegistry()
	}

	return &Agent{
		client:       client,
		model:        model,
		systemPrompt: strings.TrimSpace(cfg.SystemPrompt),
		maxSteps:     maxSteps,
		registry:     reg,
		onToolCall:   cfg.OnToolCall,
		onToolResult: cfg.OnToolResult,
	}, nil
}

// Model returns the configured Gemini model identifier.
func (a *Agent) Model() string {
	return a.model
}

// Reset clears the conversation history.
func (a *Agent) Reset() {
	a.history = nil
}

// History returns a shallow copy of the conversation history.
func (a *Agent) History() []*genai.Content {
	out := make([]*genai.Content, len(a.history))
	copy(out, a.history)
	return out
}

// Send submits a user message and runs the agent's think -> act -> observe loop
// until the model produces a final text response or MaxSteps is exceeded.
func (a *Agent) Send(ctx context.Context, userMessage string) (string, error) {
	if strings.TrimSpace(userMessage) == "" {
		return "", fmt.Errorf("user message cannot be empty")
	}

	// Snapshot history length so we can roll back cleanly if an API error occurs mid-turn.
	prevLen := len(a.history)
	a.history = append(a.history, &genai.Content{
		Role:  genai.RoleUser,
		Parts: []*genai.Part{genai.NewPartFromText(userMessage)},
	})

	genCfg := a.buildConfig()

	for step := 0; step < a.maxSteps; step++ {
		resp, err := a.client.GenerateContent(ctx, a.model, a.history, genCfg)
		if err != nil {
			a.history = a.history[:prevLen]
			return "", fmt.Errorf("generate content failed: %w", err)
		}

		if len(resp.Candidates) == 0 || resp.Candidates[0].Content == nil {
			a.history = a.history[:prevLen]
			return "", fmt.Errorf("model returned an empty response")
		}

		// Preserve the exact model content (including function calls and any thought metadata).
		a.history = append(a.history, resp.Candidates[0].Content)

		calls := resp.FunctionCalls()
		if len(calls) == 0 {
			return resp.Text(), nil
		}

		// Execute all requested tool calls and send their responses back in the next turn.
		responseParts := make([]*genai.Part, 0, len(calls))
		for _, call := range calls {
			part := a.executeToolCall(ctx, call)
			responseParts = append(responseParts, part)
		}

		a.history = append(a.history, &genai.Content{
			Role:  genai.RoleUser,
			Parts: responseParts,
		})
	}

	a.history = a.history[:prevLen]
	return "", fmt.Errorf("agent exceeded maximum tool-calling steps (%d)", a.maxSteps)
}

func (a *Agent) buildConfig() *genai.GenerateContentConfig {
	cfg := &genai.GenerateContentConfig{
		Tools: a.registry.GeminiTools(),
	}
	if a.systemPrompt != "" {
		cfg.SystemInstruction = &genai.Content{
			Parts: []*genai.Part{genai.NewPartFromText(a.systemPrompt)},
		}
	}
	return cfg
}

func (a *Agent) executeToolCall(ctx context.Context, call *genai.FunctionCall) *genai.Part {
	if a.onToolCall != nil {
		a.onToolCall(call.Name, call.Args)
	}

	tool, ok := a.registry.Get(call.Name)
	var (
		result map[string]any
		err    error
	)

	if !ok {
		err = fmt.Errorf("unknown tool %q", call.Name)
		result = map[string]any{"error": err.Error()}
	} else {
		result, err = tool.Execute(ctx, call.Args)
		if err != nil {
			result = map[string]any{"error": err.Error()}
		} else if result == nil {
			result = map[string]any{"status": "ok"}
		}
	}

	if a.onToolResult != nil {
		a.onToolResult(call.Name, result, err)
	}

	part := genai.NewPartFromFunctionResponse(call.Name, result)
	if call.ID != "" && part.FunctionResponse != nil {
		part.FunctionResponse.ID = call.ID
	}
	return part
}
