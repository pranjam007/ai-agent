package tools

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"AI_Agents/agent"
)

func TestBuiltinToolsWorkflow(t *testing.T) {
	root := t.TempDir()
	list, err := BuiltinTools(root)
	if err != nil {
		t.Fatalf("BuiltinTools failed: %v", err)
	}

	reg := agent.NewRegistry()
	if err := reg.Register(list...); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	ctx := context.Background()

	// 1. get_current_time
	timeTool, _ := reg.Get("get_current_time")
	timeRes, err := timeTool.Execute(ctx, nil)
	if err != nil {
		t.Fatalf("get_current_time failed: %v", err)
	}
	if timeRes["utc"] == "" || timeRes["local"] == "" {
		t.Fatalf("unexpected time result: %v", timeRes)
	}

	// 2. write_file
	writeTool, _ := reg.Get("write_file")
	writeRes, err := writeTool.Execute(ctx, map[string]any{
		"path":    "notes/hello.txt",
		"content": "hello from agent",
	})
	if err != nil {
		t.Fatalf("write_file failed: %v", err)
	}
	if writeRes["bytes_written"] != len("hello from agent") {
		t.Fatalf("unexpected write_file result: %v", writeRes)
	}

	// 3. read_file
	readTool, _ := reg.Get("read_file")
	readRes, err := readTool.Execute(ctx, map[string]any{"path": "notes/hello.txt"})
	if err != nil {
		t.Fatalf("read_file failed: %v", err)
	}
	if readRes["content"] != "hello from agent" {
		t.Fatalf("unexpected read_file content: %v", readRes["content"])
	}

	// 4. list_files
	listTool, _ := reg.Get("list_files")
	listRes, err := listTool.Execute(ctx, map[string]any{"path": "notes"})
	if err != nil {
		t.Fatalf("list_files failed: %v", err)
	}
	entries, ok := listRes["entries"].([]map[string]any)
	if !ok || len(entries) != 1 || entries[0]["name"] != "hello.txt" {
		t.Fatalf("unexpected list_files entries: %v", listRes["entries"])
	}
}

func TestResolveSafePathBlocksEscape(t *testing.T) {
	root := t.TempDir()

	if _, err := resolveSafePath(root, "../outside.txt"); err == nil || !strings.Contains(err.Error(), "escapes workspace root") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}

	absPath := filepath.Join(root, "file.txt")
	if _, err := resolveSafePath(root, absPath); err == nil || !strings.Contains(err.Error(), "absolute paths are not allowed") {
		t.Fatalf("expected absolute path rejection, got %v", err)
	}

	okPath, err := resolveSafePath(root, "sub/dir/file.txt")
	if err != nil {
		t.Fatalf("expected valid relative path to succeed, got %v", err)
	}
	if !strings.HasPrefix(okPath, root) {
		t.Fatalf("resolved path %q outside root %q", okPath, root)
	}

	if _, err := resolveSafePath(root, ".env"); err == nil || !strings.Contains(err.Error(), "restricted") {
		t.Fatalf("expected .env access rejection, got %v", err)
	}
	if _, err := resolveSafePath(root, ".env.example"); err != nil {
		t.Fatalf("expected .env.example to remain readable, got %v", err)
	}
}
