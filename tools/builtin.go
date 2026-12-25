package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"AI_Agents/agent"
	"google.golang.org/genai"
)

const maxReadBytes = 64 * 1024 // 64 KB limit per file read

// BuiltinTools returns a starter set of safe, workspace-scoped tools.
func BuiltinTools(rootDir string) ([]agent.Tool, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root: %w", err)
	}

	return []agent.Tool{
		newGetCurrentTimeTool(),
		newListFilesTool(absRoot),
		newReadFileTool(absRoot),
		newWriteFileTool(absRoot),
	}, nil
}

func newGetCurrentTimeTool() agent.Tool {
	return &agent.FuncTool{
		Decl: &genai.FunctionDeclaration{
			Name:        "get_current_time",
			Description: "Returns the current local date, time, UTC time, and timezone.",
			Parameters: &genai.Schema{
				Type:       genai.TypeObject,
				Properties: map[string]*genai.Schema{},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			now := time.Now()
			zone, _ := now.Zone()
			return map[string]any{
				"local":    now.Format(time.RFC3339),
				"utc":      now.UTC().Format(time.RFC3339),
				"timezone": zone,
			}, nil
		},
	}
}

func newListFilesTool(absRoot string) agent.Tool {
	return &agent.FuncTool{
		Decl: &genai.FunctionDeclaration{
			Name:        "list_files",
			Description: "Lists files and subdirectories inside a directory within the workspace.",
			Parameters: &genai.Schema{
				Type: genai.TypeObject,
				Properties: map[string]*genai.Schema{
					"path": {
						Type:        genai.TypeString,
						Description: "Relative directory path inside the workspace (defaults to '.').",
					},
				},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			relPath, _ := stringArg(args, "path")
			if strings.TrimSpace(relPath) == "" {
				relPath = "."
			}

			target, err := resolveSafePath(absRoot, relPath)
			if err != nil {
				return nil, err
			}

			entries, err := os.ReadDir(target)
			if err != nil {
				return nil, fmt.Errorf("read directory %q: %w", relPath, err)
			}

			items := make([]map[string]any, 0, len(entries))
			for _, entry := range entries {
				if entry.Name() == ".git" || isProtectedEnvFile(entry.Name()) {
					continue
				}
				kind := "file"
				if entry.IsDir() {
					kind = "dir"
				}
				items = append(items, map[string]any{
					"name": entry.Name(),
					"type": kind,
				})
			}

			return map[string]any{
				"path":    relPath,
				"entries": items,
			}, nil
		},
	}
}

func newReadFileTool(absRoot string) agent.Tool {
	return &agent.FuncTool{
		Decl: &genai.FunctionDeclaration{
			Name:        "read_file",
			Description: "Reads the UTF-8 text contents of a file within the workspace.",
			Parameters: &genai.Schema{
				Type: genai.TypeObject,
				Properties: map[string]*genai.Schema{
					"path": {
						Type:        genai.TypeString,
						Description: "Relative path to the file inside the workspace.",
					},
				},
				Required: []string{"path"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			relPath, ok := stringArg(args, "path")
			if !ok || strings.TrimSpace(relPath) == "" {
				return nil, fmt.Errorf("missing required parameter 'path'")
			}

			target, err := resolveSafePath(absRoot, relPath)
			if err != nil {
				return nil, err
			}

			info, err := os.Stat(target)
			if err != nil {
				return nil, fmt.Errorf("stat file %q: %w", relPath, err)
			}
			if info.IsDir() {
				return nil, fmt.Errorf("%q is a directory, not a file", relPath)
			}

			data, err := os.ReadFile(target)
			if err != nil {
				return nil, fmt.Errorf("read file %q: %w", relPath, err)
			}

			truncated := false
			if len(data) > maxReadBytes {
				data = data[:maxReadBytes]
				truncated = true
			}

			return map[string]any{
				"path":      relPath,
				"content":   string(data),
				"truncated": truncated,
			}, nil
		},
	}
}

func newWriteFileTool(absRoot string) agent.Tool {
	return &agent.FuncTool{
		Decl: &genai.FunctionDeclaration{
			Name:        "write_file",
			Description: "Creates or overwrites a text file within the workspace, creating parent directories if needed.",
			Parameters: &genai.Schema{
				Type: genai.TypeObject,
				Properties: map[string]*genai.Schema{
					"path": {
						Type:        genai.TypeString,
						Description: "Relative path to the file inside the workspace.",
					},
					"content": {
						Type:        genai.TypeString,
						Description: "Full text content to write to the file.",
					},
				},
				Required: []string{"path", "content"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
			relPath, ok := stringArg(args, "path")
			if !ok || strings.TrimSpace(relPath) == "" {
				return nil, fmt.Errorf("missing required parameter 'path'")
			}
			content, ok := stringArg(args, "content")
			if !ok {
				return nil, fmt.Errorf("missing required parameter 'content'")
			}

			target, err := resolveSafePath(absRoot, relPath)
			if err != nil {
				return nil, err
			}

			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, fmt.Errorf("create parent directories: %w", err)
			}
			if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
				return nil, fmt.Errorf("write file %q: %w", relPath, err)
			}

			return map[string]any{
				"path":          relPath,
				"bytes_written": len(content),
			}, nil
		},
	}
}

// resolveSafePath ensures a user- or model-supplied path stays strictly inside absRoot.
func resolveSafePath(absRoot, relPath string) (string, error) {
	if filepath.IsAbs(relPath) {
		return "", fmt.Errorf("absolute paths are not allowed: %q", relPath)
	}

	joined := filepath.Join(absRoot, relPath)
	absTarget, err := filepath.Abs(joined)
	if err != nil {
		return "", fmt.Errorf("invalid path %q: %w", relPath, err)
	}

	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return "", fmt.Errorf("invalid path %q: %w", relPath, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes workspace root", relPath)
	}
	if isProtectedEnvFile(filepath.Base(absTarget)) {
		return "", fmt.Errorf("access to %q is restricted to protect secrets", relPath)
	}

	return absTarget, nil
}

func isProtectedEnvFile(name string) bool {
	lower := strings.ToLower(name)
	if lower == ".env" {
		return true
	}
	return strings.HasPrefix(lower, ".env.") && lower != ".env.example"
}

func stringArg(args map[string]any, key string) (string, bool) {
	if args == nil {
		return "", false
	}
	raw, exists := args[key]
	if !exists {
		return "", false
	}
	s, ok := raw.(string)
	return s, ok
}
