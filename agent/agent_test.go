package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/genai"
)

type mockModelClient struct {
	responses []*genai.GenerateContentResponse
	calls     int
	seen      [][]*genai.Content
}

func (m *mockModelClient) GenerateContent(ctx context.Context, model string, contents []*genai.Content, config *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	snapshot := make([]*genai.Content, len(contents))
	copy(snapshot, contents)
	m.seen = append(m.seen, snapshot)

	if m.calls >= len(m.responses) {
		return nil, fmt.Errorf("unexpected GenerateContent call #%d", m.calls+1)
	}
	resp := m.responses[m.calls]
	m.calls++
	return resp, nil
}

func TestRegistryRegisterAndValidate(t *testing.T) {
	reg := NewRegistry()

	toolA := &FuncTool{
		Decl: &genai.FunctionDeclaration{Name: "alpha", Description: "first"},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			return map[string]any{"ok": true}, nil
		},
	}
	toolB := &FuncTool{
		Decl: &genai.FunctionDeclaration{Name: "beta", Description: "second"},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			return map[string]any{"ok": true}, nil
		},
	}

	if err := reg.Register(toolB, toolA); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := reg.Register(toolA); err == nil {
		t.Fatal("expected error registering duplicate tool name")
	}
	if err := reg.Register(&FuncTool{Decl: &genai.FunctionDeclaration{}}); err == nil {
		t.Fatal("expected error registering empty tool name")
	}

	names := reg.Names()
	if len(names) != 2 || names[0] != "alpha" || names[1] != "beta" {
		t.Fatalf("expected sorted names [alpha beta], got %v", names)
	}

	gTools := reg.GeminiTools()
	if len(gTools) != 1 || len(gTools[0].FunctionDeclarations) != 2 {
		t.Fatalf("unexpected GeminiTools output: %+v", gTools)
	}
}

func TestAgentToolCallingLoop(t *testing.T) {
	reg := NewRegistry()
	err := reg.Register(&FuncTool{
		Decl: &genai.FunctionDeclaration{
			Name:        "multiply",
			Description: "Multiplies two numbers",
		},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			a, _ := args["a"].(float64)
			b, _ := args["b"].(float64)
			return map[string]any{"product": a * b}, nil
		},
	})
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	mock := &mockModelClient{
		responses: []*genai.GenerateContentResponse{
			{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: genai.RoleModel,
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "call-42",
										Name: "multiply",
										Args: map[string]any{"a": float64(6), "b": float64(7)},
									},
								},
							},
						},
					},
				},
			},
			{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role:  genai.RoleModel,
							Parts: []*genai.Part{genai.NewPartFromText("6 * 7 is 42.")},
						},
					},
				},
			},
		},
	}

	var toolCalled string
	ag, err := NewWithModelClient(mock, Config{
		Model:        "gemini-2.5-flash",
		SystemPrompt: "Be concise.",
		Registry:     reg,
		OnToolCall: func(name string, args map[string]any) {
			toolCalled = name
		},
	})
	if err != nil {
		t.Fatalf("NewWithModelClient failed: %v", err)
	}

	reply, err := ag.Send(context.Background(), "What is 6 * 7?")
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if reply != "6 * 7 is 42." {
		t.Fatalf("unexpected reply: %q", reply)
	}
	if toolCalled != "multiply" {
		t.Fatalf("expected OnToolCall to see 'multiply', got %q", toolCalled)
	}
	if mock.calls != 2 {
		t.Fatalf("expected 2 model calls, got %d", mock.calls)
	}

	// Verify FunctionResponse carried the matching call ID and tool output.
	secondTurnHistory := mock.seen[1]
	if len(secondTurnHistory) != 3 {
		t.Fatalf("expected 3 history items on second turn, got %d", len(secondTurnHistory))
	}
	fnResp := secondTurnHistory[2].Parts[0].FunctionResponse
	if fnResp == nil {
		t.Fatal("expected FunctionResponse part")
	}
	if fnResp.ID != "call-42" || fnResp.Name != "multiply" {
		t.Fatalf("unexpected FunctionResponse metadata: id=%q name=%q", fnResp.ID, fnResp.Name)
	}
	if got := fnResp.Response["product"]; got != float64(42) {
		t.Fatalf("expected product=42, got %v", got)
	}

	// Final history should contain 4 entries: user, model(fc), user(fr), model(text).
	if len(ag.History()) != 4 {
		t.Fatalf("expected 4 history entries, got %d", len(ag.History()))
	}

	ag.Reset()
	if len(ag.History()) != 0 {
		t.Fatalf("expected empty history after Reset, got %d", len(ag.History()))
	}
}

func TestAgentUnknownToolRecoveredGracefully(t *testing.T) {
	mock := &mockModelClient{
		responses: []*genai.GenerateContentResponse{
			{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: genai.RoleModel,
							Parts: []*genai.Part{
								{FunctionCall: &genai.FunctionCall{Name: "missing_tool"}},
							},
						},
					},
				},
			},
			{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role:  genai.RoleModel,
							Parts: []*genai.Part{genai.NewPartFromText("Sorry, I do not have that tool.")},
						},
					},
				},
			},
		},
	}

	ag, err := NewWithModelClient(mock, Config{Model: "test-model"})
	if err != nil {
		t.Fatalf("NewWithModelClient failed: %v", err)
	}

	reply, err := ag.Send(context.Background(), "Run missing tool")
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if reply != "Sorry, I do not have that tool." {
		t.Fatalf("unexpected reply: %q", reply)
	}

	fnResp := mock.seen[1][2].Parts[0].FunctionResponse
	errMsg, _ := fnResp.Response["error"].(string)
	if !strings.Contains(errMsg, "unknown tool") {
		t.Fatalf("expected unknown tool error in response, got %v", fnResp.Response)
	}
}

func TestAgentMaxStepsGuardAndRollback(t *testing.T) {
	loopResp := &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{
			{
				Content: &genai.Content{
					Role: genai.RoleModel,
					Parts: []*genai.Part{
						{FunctionCall: &genai.FunctionCall{Name: "noop"}},
					},
				},
			},
		},
	}

	reg := NewRegistry()
	_ = reg.Register(&FuncTool{
		Decl: &genai.FunctionDeclaration{Name: "noop"},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			return map[string]any{"status": "ok"}, nil
		},
	})

	mock := &mockModelClient{
		responses: []*genai.GenerateContentResponse{loopResp, loopResp},
	}

	ag, err := NewWithModelClient(mock, Config{Model: "test-model", MaxSteps: 2, Registry: reg})
	if err != nil {
		t.Fatalf("NewWithModelClient failed: %v", err)
	}

	_, err = ag.Send(context.Background(), "Loop forever")
	if err == nil || !strings.Contains(err.Error(), "exceeded maximum tool-calling steps") {
		t.Fatalf("expected max-steps error, got %v", err)
	}
	if len(ag.History()) != 0 {
		t.Fatalf("expected history rollback on failure, got %d entries", len(ag.History()))
	}
}

func TestAgentRequiresExplicitModel(t *testing.T) {
	mock := &mockModelClient{}
	if _, err := NewWithModelClient(mock, Config{}); err == nil || !strings.Contains(err.Error(), "model is required") {
		t.Fatalf("expected model required error, got %v", err)
	}
}
