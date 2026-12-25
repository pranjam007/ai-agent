# Architecture & Project Design

This document describes the architecture, file-by-file structure, setup, and Go project layout conventions used in this repository.

---

## 1. High-Level Architecture

This project is a modular CLI AI Agent written in Go using the official Google GenAI SDK (`google.golang.org/genai`). It implements a multi-turn **think → act → observe** tool-calling loop backed by workspace-scoped local tools.

```text
main.go (CLI / REPL + flags)
  ├── loads .env via env.go
  ├── creates genai.Client (Gemini API)
  ├── creates agent.Registry & registers tools from tools/builtin.go
  └── creates agent.Agent (agent/agent.go)
        └── Send(userMessage):
              1. Appends user message to conversation history
              2. Calls Gemini (ModelClient.GenerateContent) with tool schemas
              3. If model returns FunctionCalls -> dispatches via Registry -> appends FunctionResponses -> loops
              4. If model returns plain text -> returns reply (or rolls back history on error / max steps)
```

### Package Dependency Direction

```text
main ──▶ agent
main ──▶ tools ──▶ agent
```

- `agent` has no dependency on `tools` or `main`, keeping the core reasoning loop reusable and testable.
- `tools` depends only on the `agent.Tool` / `agent.FuncTool` abstractions and the GenAI schema types.
- `main` wires configuration, SDK client, registry, built-in tools, and user I/O together.

---

## 2. File-by-File Breakdown

### Root (`package main`)

- **[`main.go`](../main.go)** — Application entrypoint and CLI.
  - `main()` delegates to `run() error` so errors are handled in one place and exit cleanly with code `1`.
  - Loads `.env`, parses CLI flags (`-model`, `-dir`, `-max-steps`, `-system`, `-prompt`), and validates that `GEMINI_API_KEY` (or `GOOGLE_API_KEY`) and a Gemini model ID are present.
  - Initializes the `genai.Client`, creates an `agent.Registry`, registers built-in workspace tools scoped to `-dir`, attaches `OnToolCall` and `OnToolResult` logging hooks, and constructs the `agent.Agent`.
  - Supports **single-shot mode** (`-prompt`) and an **interactive REPL** (`You>` / `Agent>`) with `/tools`, `/clear`, `/help`, and `/exit` commands.
- **[`env.go`](../env.go)** — Zero-dependency `.env` file loader.
  - `loadDotEnv(path)` parses `KEY=VALUE` lines, ignoring comments, blank lines, optional `export ` prefixes, and matching single/double quotes.
  - Ignores missing `.env` files and never overwrites environment variables already set in the shell.
- **[`env_test.go`](../env_test.go)** — Unit tests for `loadDotEnv`.
  - Verifies quoted values, `export` syntax, shell precedence over `.env`, and missing-file handling using `t.TempDir()`.

### Core Agent Package (`package agent`)

- **[`agent/agent.go`](../agent/agent.go)** — Multi-turn conversation state and tool-calling loop.
  - Defines a consumer-side `ModelClient` interface (with a private `genaiClientAdapter`) so the loop can be unit-tested with mocks without making network calls.
  - `Config` and `Agent` hold the model ID, system prompt, `MaxSteps` (default `10`), `Registry`, lifecycle callbacks (`OnToolCall`, `OnToolResult`), and conversation `history`.
  - `New(...)` and `NewWithModelClient(...)` validate configuration and initialize an `Agent`.
  - `Send(ctx, userMessage)` drives the loop up to `maxSteps`: sends history + tool declarations to the model, preserves exact model `Content` (including function calls and thought metadata), executes requested `FunctionCalls()` via `executeToolCall`, and returns `FunctionResponse` parts (preserving `call.ID`) in the next turn.
  - **Transactional rollback**: snapshots `len(a.history)` before each turn and rolls back if an API error, empty response, or `maxSteps` limit occurs mid-turn.
  - **Graceful tool error handling**: unknown tools or execution errors are returned to the model as `{"error": "..."}` payloads rather than aborting the turn.
- **[`agent/registry.go`](../agent/registry.go)** — Tool interface and dispatch registry.
  - `Tool` interface requires `Declaration() *genai.FunctionDeclaration` and `Execute(ctx, args) (map[string]any, error)`.
  - `FuncTool` provides a lightweight struct wrapper to define tools from a declaration and handler function.
  - `Registry` registers tools by unique non-empty name, retrieves them with `Get(name)`, lists sorted names with `Names()`, and formats them for the Gemini SDK via `GeminiTools()`.
- **[`agent/agent_test.go`](../agent/agent_test.go)** — Unit tests for `Agent` and `Registry`.
  - Uses `mockModelClient` to test registry validation, end-to-end tool calling (including `call.ID` propagation, history length, and `Reset()`), unknown-tool recovery, `MaxSteps` enforcement with history rollback, and required model validation.

### Built-In Tools Package (`package tools`)

- **[`tools/builtin.go`](../tools/builtin.go)** — Workspace-scoped starter tools.
  - `BuiltinTools(rootDir)` resolves `rootDir` to an absolute path and creates four `agent.Tool` implementations:
    1. `get_current_time` — Returns local RFC3339 time, UTC time, and timezone.
    2. `list_files` — Lists files and subdirectories within a relative workspace path, omitting `.git` and protected `.env*` files.
    3. `read_file` — Reads UTF-8 file contents up to `64 KB` (`maxReadBytes`), setting a `truncated` flag when capped.
    4. `write_file` — Creates parent directories as needed (`os.MkdirAll`) and writes/overwrites a text file.
  - **Path safety**: `resolveSafePath` blocks absolute paths, prevents `..` traversal outside `absRoot`, and restricts access to `.env` and `.env.*` files (while keeping `.env.example` accessible).
- **[`tools/builtin_test.go`](../tools/builtin_test.go)** — Unit tests for built-in tools and path sandboxing.
  - Verifies the full workflow (`get_current_time`, `write_file`, `read_file`, `list_files`) inside a temp directory and confirms `resolveSafePath` rejects directory traversal, absolute paths, and `.env` access.

### Project Configuration & Auxiliary Files

- **[`go.mod`](../go.mod)** & **[`go.sum`](../go.sum)** — Go module definition and dependency checksums (`google.golang.org/genai` is the only direct external dependency).
- **[`README.md`](../README.md)** — Quick start, CLI flags, interactive commands, custom tool example, and test instructions.
- **[`.env.example`](../.env.example)** & `.env` — Environment configuration template and local untracked secrets file (`GEMINI_API_KEY`, `GEMINI_MODEL`).
- **[`.gitignore`](../.gitignore)** — Excludes `.env`, compiled binaries (`ai-agent`, `ai-agent.exe`), and JetBrains IDE files (`.idea/`, `*.iml`).

---

## 3. Project Setup

- **Single Go module** at the repository root with `package main` in the root directory and focused subpackages (`agent`, `tools`).
- **Minimal dependencies**: uses the Go standard library (`flag`, `bufio`, `os`, `path/filepath`, `encoding/json`, `testing`) plus `google.golang.org/genai`.
- **Common commands**:
  - Run interactively: `go run .`
  - Run single prompt: `go run . -prompt "..."`
  - Run tests: `go test ./...`
  - Build binary: `go build -o ai-agent.exe .`

---

## 4. Go Project Layout Assessment

This setup is **idiomatic for a small-to-medium Go CLI** and aligns with the official Go module organization guidelines (*"Organizing a Go module"* on go.dev).

### Standard Practices Followed

- **Flat root `package main` + small subpackages (`agent/`, `tools/`)**: Recommended by Go for single-binary applications instead of prematurely adding `cmd/` or `pkg/` layers.
- **Co-located tests**: `*_test.go` files live alongside the implementation files in every package.
- **Consumer-defined interfaces**: `ModelClient` in `agent/agent.go` decouples core logic from the live Gemini SDK client for fast, deterministic unit tests.
- **`main()` delegating to `run() error`**: Ensures `defer` statements execute cleanly and centralizes error reporting.
- **Short, lowercase package names**: `agent` and `tools` avoid naming stutter.

### Minor Deviations & Future Growth Notes

1. **Module path in `go.mod`**: `module AI_Agents` uses uppercase letters and an underscore. Standard Go module paths are lowercase without underscores, and typically domain-prefixed when shared (e.g., `github.com/<user>/ai-agents` or `ai-agents` locally).
2. **`// indirect` marker in `go.mod`**: `google.golang.org/genai` is directly imported in source files, so running `go mod tidy` will move it out of the indirect block.
3. **Scaling to `cmd/` and `internal/`**: Right now `agent` and `tools` are top-level packages (importable by external Go modules). If this repository stays a private CLI app and grows larger or adds multiple binaries, the standard Go evolution is:
   ```text
   cmd/ai-agent/main.go   # CLI entrypoint(s)
   internal/agent/        # Compiler-enforced private packages
   internal/tools/
   ```
