package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadReturnsDefaultsWhenConfigMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	wantDBPath := filepath.Join(home, ".gappd", "db.sqlite")
	if cfg.DBPath != wantDBPath {
		t.Fatalf("cfg.DBPath = %q, want %q", cfg.DBPath, wantDBPath)
	}
	if cfg.AI.Provider != ProviderLlamaCpp {
		t.Fatalf("cfg.AI.Provider = %q, want %q", cfg.AI.Provider, ProviderLlamaCpp)
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path := writeConfigFile(t, home, "mystery = true\n")
	_, err := Load()
	if err == nil {
		t.Fatal("Load error = nil, want error")
	}
	if !strings.Contains(err.Error(), "unknown config keys in "+path) {
		t.Fatalf("Load error = %q, want unknown key context", err)
	}
	if !strings.Contains(err.Error(), "mystery") {
		t.Fatalf("Load error = %q, want unknown key name", err)
	}
}

func TestLoadToleratesGoogleCalendarConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeConfigFile(t, home, "[google]\nclient_id = \"id\"\nclient_secret = \"secret\"\ntoken_path = \"token.json\"\n")
	if _, err := Load(); err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
}

func TestLoadAcceptsLlamaCppProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeConfigFile(t, home, "[ai]\nprovider = \"llamacpp\"\nmodel = \"LiquidAI/LFM2-2.6B-Transcript-GGUF\"\nendpoint = \"http://127.0.0.1:11436\"\ntemperature = 0.3\n")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.AI.Provider != ProviderLlamaCpp {
		t.Fatalf("cfg.AI.Provider = %q, want %q", cfg.AI.Provider, ProviderLlamaCpp)
	}
}

func TestLoadMigratesLegacyPiToLocal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeConfigFile(t, home, "[ai]\nprovider = \"pi\"\nmodel = \"local-model\"\nendpoint = \"http://local\"\npi_provider = \"anthropic\"\npi_model = \"claude\"\ntemperature = 0.3\n")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.AI.Provider != ProviderLlamaCpp || cfg.AI.Model != "local-model" {
		t.Fatalf("AI config = %+v", cfg.AI)
	}
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home, ".gappd", "config.toml"))
	if strings.Contains(string(data), "pi_provider") || strings.Contains(string(data), "pi_model") {
		t.Fatalf("saved legacy Pi keys: %s", data)
	}
}

func TestLoadAcceptsCodexWithAbsoluteExecutable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeConfigFile(t, home, "[ai]\nprovider = \"codex_exec\"\nmodel = \"local\"\nendpoint = \"http://local\"\ncodex_executable = \"/opt/codex\"\ncodex_model = \"fake-1-alder\"\ntemperature = 0.3\n")
	cfg, err := Load()
	if err != nil || cfg.AI.AgentExecutable != "/opt/codex" || cfg.AI.AgentModel != "fake-1-alder" || cfg.AI.LegacyCodexExecutable != "" {
		t.Fatalf("Load() = %+v, %v", cfg.AI, err)
	}
}

func TestLoadRejectsRelativeCodexExecutable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeConfigFile(t, home, "[ai]\nprovider = \"codex_exec\"\nmodel = \"local\"\nendpoint = \"http://local\"\nagent_executable = \"bin/codex\"\ntemperature = 0.3\n")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Fatalf("Load() error = %v", err)
	}
}

func TestLoadRejectsUnsupportedProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeConfigFile(t, home, "[ai]\nprovider = \"remote\"\nmodel = \"x\"\nendpoint = \"http://localhost\"\ntemperature = 0.3\n")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "unsupported AI provider") {
		t.Fatalf("Load error = %v, want unsupported provider", err)
	}
}

func TestLoadExpandsTildeDBPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	writeConfigFile(t, home, "db_path = \"~/.gappd/custom.sqlite\"\n")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	want := filepath.Join(home, ".gappd", "custom.sqlite")
	if cfg.DBPath != want {
		t.Fatalf("cfg.DBPath = %q, want %q", cfg.DBPath, want)
	}
}

func writeConfigFile(t *testing.T, home, content string) string {
	t.Helper()
	configDir := filepath.Join(home, ".gappd")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("MkdirAll returned error: %v", err)
	}
	path := filepath.Join(configDir, "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	return path
}
