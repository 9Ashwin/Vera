package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSkipDotEnvAndExplicitEmptyEnvPreservation(t *testing.T) {
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, ".env")
	if err := os.WriteFile(envPath, []byte("DB_NAME=should_not_override\nLLM_EMBEDDING_MODEL=BAAI/bge-m3\n"), 0o600); err != nil {
		t.Fatalf("write temp .env: %v", err)
	}

	t.Chdir(tmpDir)

	t.Run("VERA_SKIP_DOTENV ignores .env", func(t *testing.T) {
		t.Setenv("VERA_SKIP_DOTENV", "1")
		t.Setenv("DB_NAME", "")
		t.Setenv("LLM_EMBEDDING_MODEL", "")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.DBName != "vera" {
			t.Fatalf("DBName = %q, want default %q when VERA_SKIP_DOTENV=1", cfg.DBName, "vera")
		}
		if cfg.LLMEmbedModel != "" {
			t.Fatalf("LLMEmbedModel = %q, want empty when VERA_SKIP_DOTENV=1", cfg.LLMEmbedModel)
		}
		if cfg.LLMDisableThinking {
			t.Fatal("LLMDisableThinking = true, want default false")
		}
	})

	t.Run("explicit empty env var is preserved over .env", func(t *testing.T) {
		t.Setenv("VERA_SKIP_DOTENV", "0")
		t.Setenv("DB_NAME", "isolated_db")
		// Explicitly set empty string to disable optional embedding model even if .env defines one.
		t.Setenv("LLM_EMBEDDING_MODEL", "")
		t.Setenv("LLM_DISABLE_THINKING", "true")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.DBName != "isolated_db" {
			t.Fatalf("DBName = %q, want %q", cfg.DBName, "isolated_db")
		}
		if cfg.LLMEmbedModel != "" {
			t.Fatalf("LLMEmbedModel = %q, want empty preserved over .env", cfg.LLMEmbedModel)
		}
		if !cfg.LLMDisableThinking {
			t.Fatal("LLMDisableThinking = false, want true when set in env")
		}
	})
}
