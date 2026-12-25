package agent

import (
	"context"
	"fmt"
	"sort"

	"google.golang.org/genai"
)

// Tool represents a capability the AI agent can invoke during its reasoning loop.
type Tool interface {
	// Declaration returns the Gemini function schema describing this tool.
	Declaration() *genai.FunctionDeclaration
	// Execute runs the tool with the model-supplied arguments and returns a
	// JSON-serializable map that will be sent back to the model as the tool result.
	Execute(ctx context.Context, args map[string]any) (map[string]any, error)
}

// FuncTool is a convenient helper for defining a Tool from a schema and handler function.
type FuncTool struct {
	Decl    *genai.FunctionDeclaration
	Handler func(ctx context.Context, args map[string]any) (map[string]any, error)
}

func (f *FuncTool) Declaration() *genai.FunctionDeclaration {
	return f.Decl
}

func (f *FuncTool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	return f.Handler(ctx, args)
}

// Registry stores tools by name and exports Gemini tool declarations.
type Registry struct {
	tools map[string]Tool
}

// NewRegistry creates an empty tool registry.
func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]Tool),
	}
}

// Register adds one or more tools to the registry.
// Returns an error if a tool has an empty declaration name or duplicates an existing tool.
func (r *Registry) Register(tools ...Tool) error {
	for _, t := range tools {
		if t == nil || t.Declaration() == nil || t.Declaration().Name == "" {
			return fmt.Errorf("tool must have a non-empty declaration name")
		}
		name := t.Declaration().Name
		if _, exists := r.tools[name]; exists {
			return fmt.Errorf("tool %q is already registered", name)
		}
		r.tools[name] = t
	}
	return nil
}

// Get retrieves a tool by name.
func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// Names returns all registered tool names in alphabetical order.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// GeminiTools returns the registered tools formatted for GenerateContentConfig.Tools.
func (r *Registry) GeminiTools() []*genai.Tool {
	if r == nil || len(r.tools) == 0 {
		return nil
	}
	names := r.Names()
	decls := make([]*genai.FunctionDeclaration, 0, len(names))
	for _, name := range names {
		decls = append(decls, r.tools[name].Declaration())
	}
	return []*genai.Tool{
		{FunctionDeclarations: decls},
	}
}
