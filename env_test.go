package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")

	content := `# Comment line
GEMINI_API_KEY="test-secret-key"
GEMINI_MODEL='gemini-2.5-pro'
export CUSTOM_VAR=plain_value
EXISTING_VAR=from_dotenv
`
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	// Ensure clean test isolation.
	t.Setenv("EXISTING_VAR", "from_shell")
	os.Unsetenv("GEMINI_API_KEY")
	os.Unsetenv("GEMINI_MODEL")
	os.Unsetenv("CUSTOM_VAR")
	t.Cleanup(func() {
		os.Unsetenv("GEMINI_API_KEY")
		os.Unsetenv("GEMINI_MODEL")
		os.Unsetenv("CUSTOM_VAR")
	})

	if err := loadDotEnv(envPath); err != nil {
		t.Fatalf("loadDotEnv failed: %v", err)
	}

	if got := os.Getenv("GEMINI_API_KEY"); got != "test-secret-key" {
		t.Fatalf("GEMINI_API_KEY = %q, want %q", got, "test-secret-key")
	}
	if got := os.Getenv("GEMINI_MODEL"); got != "gemini-2.5-pro" {
		t.Fatalf("GEMINI_MODEL = %q, want %q", got, "gemini-2.5-pro")
	}
	if got := os.Getenv("CUSTOM_VAR"); got != "plain_value" {
		t.Fatalf("CUSTOM_VAR = %q, want %q", got, "plain_value")
	}
	if got := os.Getenv("EXISTING_VAR"); got != "from_shell" {
		t.Fatalf("EXISTING_VAR = %q, want shell value %q", got, "from_shell")
	}
}

func TestLoadDotEnvMissingFileIsIgnored(t *testing.T) {
	if err := loadDotEnv(filepath.Join(t.TempDir(), "nonexistent.env")); err != nil {
		t.Fatalf("expected nil error for missing .env, got %v", err)
	}
}
