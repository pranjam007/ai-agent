# Go AI Agent (Gemini API)

A clean, modular AI agent built from scratch in Go using the official Google GenAI SDK (`google.golang.org/genai`).

## Project Structure

- `main.go` — Interactive CLI chat and single-prompt runner.
- `agent/agent.go` — Multi-turn conversation state and tool-calling (`think -> act -> observe`) loop.
- `agent/registry.go` — Extensible `Tool` interface and `Registry` for declaring and dispatching tools.
- `tools/builtin.go` — Workspace-scoped starter tools (`get_current_time`, `list_files`, `read_file`, `write_file`).

## Quick Start

1. Get a Gemini API key from Google AI Studio and either:
   - Copy `.env.example` to `.env` and set both `GEMINI_API_KEY` and `GEMINI_MODEL` (`.env` is gitignored), **or**
   - Set them in PowerShell:
     ```powershell
     $env:GEMINI_API_KEY = "your-api-key"
     $env:GEMINI_MODEL = "your-model-id"
     ```

2. Run the interactive agent:
   ```powershell
   go run .
   ```

3. Or run a single prompt directly:
   ```powershell
   go run . -prompt "List the files in this workspace and summarize what this project does."
   ```

## CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-model` | `GEMINI_MODEL` (required) | Gemini model ID to use (no hardcoded default) |
| `-dir` | `.` | Workspace root directory accessible to file tools |
| `-max-steps` | `10` | Maximum tool-calling iterations per user turn |
| `-system` | built-in assistant prompt | Custom system prompt |
| `-prompt` | *(empty)* | Optional single-shot prompt (exits after answering) |

## Interactive Commands

- `/tools` — List registered tools
- `/clear` — Clear conversation history
- `/help` — Show available commands
- `/exit` — Quit

## Adding a Custom Tool

Define a tool with `&agent.FuncTool` (or implement `agent.Tool`) and register it with `registry.Register(...)`:

```go
myTool := &agent.FuncTool{
    Decl: &genai.FunctionDeclaration{
        Name:        "add_numbers",
        Description: "Adds two numbers together.",
        Parameters: &genai.Schema{
            Type: genai.TypeObject,
            Properties: map[string]*genai.Schema{
                "a": {Type: genai.TypeNumber, Description: "First number"},
                "b": {Type: genai.TypeNumber, Description: "Second number"},
            },
            Required: []string{"a", "b"},
        },
    },
    Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
        a, _ := args["a"].(float64)
        b, _ := args["b"].(float64)
        return map[string]any{"sum": a + b}, nil
    },
}

_ = registry.Register(myTool)
```

## Running Tests

```powershell
go test ./...
```
