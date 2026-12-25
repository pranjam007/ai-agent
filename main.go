package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"AI_Agents/agent"
	"AI_Agents/tools"
	"google.golang.org/genai"
)

const defaultSystemPrompt = `You are a helpful, concise AI assistant with access to local workspace tools.
Use tools whenever you need to inspect or modify workspace files or check the current time.
When you modify or inspect files, clearly summarize what you found or changed.`

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadDotEnv(".env"); err != nil {
		return err
	}

	modelFlag := flag.String("model", os.Getenv("GEMINI_MODEL"), "Gemini model ID to use (required via -model or GEMINI_MODEL)")
	dirFlag := flag.String("dir", ".", "Workspace directory accessible to file tools")
	maxStepsFlag := flag.Int("max-steps", agent.DefaultMaxSteps, "Maximum tool-calling steps per turn")
	systemFlag := flag.String("system", defaultSystemPrompt, "System instruction for the agent")
	promptFlag := flag.String("prompt", "", "Run a single prompt non-interactively and exit")
	flag.Parse()

	if os.Getenv("GEMINI_API_KEY") == "" && os.Getenv("GOOGLE_API_KEY") == "" {
		return fmt.Errorf("GEMINI_API_KEY is not set.\nAdd GEMINI_API_KEY=your-api-key to a .env file, or set it in PowerShell with: $env:GEMINI_API_KEY=\"your-api-key\"")
	}
	if strings.TrimSpace(*modelFlag) == "" {
		return fmt.Errorf("no Gemini model specified.\nAdd GEMINI_MODEL=<model-id> to your .env file, set $env:GEMINI_MODEL, or pass -model <model-id>")
	}

	ctx := context.Background()

	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		return fmt.Errorf("create Gemini client: %w", err)
	}

	registry := agent.NewRegistry()
	builtinTools, err := tools.BuiltinTools(*dirFlag)
	if err != nil {
		return fmt.Errorf("initialize built-in tools: %w", err)
	}
	if err := registry.Register(builtinTools...); err != nil {
		return fmt.Errorf("register tools: %w", err)
	}

	aiAgent, err := agent.New(client, agent.Config{
		Model:        *modelFlag,
		SystemPrompt: *systemFlag,
		MaxSteps:     *maxStepsFlag,
		Registry:     registry,
		OnToolCall: func(name string, args map[string]any) {
			encoded, _ := json.Marshal(args)
			fmt.Printf("  [tool] %s(%s)\n", name, string(encoded))
		},
		OnToolResult: func(name string, result map[string]any, toolErr error) {
			if toolErr != nil {
				fmt.Printf("  [tool:%s error] %v\n", name, toolErr)
			}
		},
	})
	if err != nil {
		return fmt.Errorf("create agent: %w", err)
	}

	// Single-shot mode if -prompt was provided.
	if strings.TrimSpace(*promptFlag) != "" {
		reply, err := aiAgent.Send(ctx, *promptFlag)
		if err != nil {
			return err
		}
		fmt.Println(reply)
		return nil
	}

	// Interactive REPL mode.
	fmt.Printf("AI Agent ready (model: %s)\n", aiAgent.Model())
	fmt.Printf("Tools: %s\n", strings.Join(registry.Names(), ", "))
	fmt.Println("Type /help for commands, or /exit to quit.")
	fmt.Println()

	scanner := bufio.NewScanner(os.Stdin)
	// Support longer prompts up to 1 MB.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for {
		fmt.Print("You> ")
		if !scanner.Scan() {
			break
		}

		input := strings.TrimSpace(scanner.Text())
		if input == "" {
			continue
		}

		switch input {
		case "/exit", "/quit":
			fmt.Println("Goodbye!")
			return nil
		case "/clear":
			aiAgent.Reset()
			fmt.Println("Conversation history cleared.")
			continue
		case "/tools":
			fmt.Printf("Registered tools: %s\n", strings.Join(registry.Names(), ", "))
			continue
		case "/help":
			fmt.Println("Commands:")
			fmt.Println("  /tools  - list available tools")
			fmt.Println("  /clear  - clear conversation history")
			fmt.Println("  /exit   - quit the agent")
			continue
		}

		reply, err := aiAgent.Send(ctx, input)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Agent error: %v\n\n", err)
			continue
		}

		fmt.Printf("\nAgent> %s\n\n", reply)
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	return nil
}
