package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/config"
)

func TestManagedLocalAISetupRepairsLegacyOllamaConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeAppConfigFile(t, home, legacyOllamaConfig())

	cfg, err := loadManagedLocalAIRepairConfig()
	if err != nil {
		t.Fatalf("loadManagedLocalAIRepairConfig() error = %v", err)
	}
	if err := applyManagedLocalAI(&cfg, config.DefaultLlamaCppEndpoint, config.DefaultLlamaCppModel, 0, false); err != nil {
		t.Fatalf("applyManagedLocalAI() error = %v", err)
	}
	if err := config.Save(cfg); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	saved, err := config.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	assertManagedLocalAIConfig(t, saved, home)
}

func TestUseCodexCommandPreflightsAndSaves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	executable := fakeCodexCommand(t)
	cmd := appConfigUseAgentCmd()
	cmd.SetArgs([]string{"--agent", config.ProviderCodexExec, "--executable", executable, "--model", "fake-1-alder", "--reasoning-effort", "medium"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil || cfg.AI.Provider != config.ProviderCodexExec || cfg.AI.AgentModel != "fake-1-alder" || cfg.AI.AgentReasoningEffort != "medium" {
		t.Fatalf("Load() = %+v, %v", cfg.AI, err)
	}
}

func TestUseCodexCommandSavesTheDefaultAsUnset(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cmd := appConfigUseAgentCmd()
	cmd.SetArgs([]string{"--agent", config.ProviderCodexExec, "--executable", fakeCodexCommand(t)})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil || cfg.AI.Provider != config.ProviderCodexExec || cfg.AI.AgentModel != "" || cfg.AI.AgentReasoningEffort != "" {
		t.Fatalf("Load() = %+v, %v", cfg.AI, err)
	}
}

func TestUseCodexCommandRefusesAPickedFormerDefaultThatIsGone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cmd := appConfigUseAgentCmd()
	cmd.SetArgs([]string{"--agent", config.ProviderCodexExec, "--executable", fakeCodexCommand(t), "--model", "gpt-5.6-terra", "--reasoning-effort", "medium"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "does not offer") {
		t.Fatalf("Execute() = %v, want the picked model refused, not replaced", err)
	}
}

func TestSwitchingInstallsKeepsAnAcceptedFormerDefaultUnmarked(t *testing.T) {
	former := ai.AgentSelection{Model: "gpt-5.6-terra", Effort: "medium"}
	cfg := config.Config{AI: config.AI{Provider: config.ProviderCodexExec, AgentExecutable: "/old/codex", AgentModel: former.Model, AgentReasoningEffort: former.Effort}}
	applyAgent(&cfg, config.ProviderCodexExec, "/new/codex", former)
	if cfg.AI.AgentModelChosen || cfg.AI.AgentExecutable != "/new/codex" {
		t.Fatalf("AI config = %+v, want a new install and no new choice", cfg.AI)
	}
}

func TestPickingAFormerDefaultFromAnotherInstallIsAChoice(t *testing.T) {
	for name, test := range map[string]struct {
		savedInstallListsIt bool
		wantChosen          bool
	}{
		"Settings showed Default":   {savedInstallListsIt: false, wantChosen: true},
		"Settings showed the model": {savedInstallListsIt: true, wantChosen: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			withoutIt, withIt := fakeCodexCommand(t), fakeCodexCommand(t)
			script := strings.ReplaceAll(fakeCodexCommandScript, "fake-1-alder", "gpt-5.6-terra")
			if err := os.WriteFile(withIt, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.AI.Provider, cfg.AI.AgentExecutable = config.ProviderCodexExec, withoutIt
			if test.savedInstallListsIt {
				cfg.AI.AgentExecutable = withIt
			}
			cfg.AI.AgentModel, cfg.AI.AgentReasoningEffort = "gpt-5.6-terra", "medium"
			if err := config.Save(cfg); err != nil {
				t.Fatal(err)
			}
			cmd := appConfigUseAgentCmd()
			cmd.SetArgs([]string{"--agent", config.ProviderCodexExec, "--executable", withIt, "--model", "gpt-5.6-terra", "--reasoning-effort", "medium"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if cfg, err = config.Load(); err != nil || cfg.AI.AgentModel != "gpt-5.6-terra" || cfg.AI.AgentModelChosen != test.wantChosen {
				t.Fatalf("AI config = %+v, %v; want chosen = %v", cfg.AI, err, test.wantChosen)
			}
		})
	}
}

func TestApplyCodexPreservesLocalSettings(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	applyAgent(&cfg, config.ProviderCodexExec, "/opt/codex", ai.AgentSelection{Model: "fake-1-alder", Effort: "medium"})
	if cfg.AI.Provider != config.ProviderCodexExec || cfg.AI.AgentModel != "fake-1-alder" {
		t.Fatalf("AI config = %+v", cfg.AI)
	}
	if cfg.AI.Model != config.DefaultLlamaCppModel || cfg.AI.Endpoint != config.DefaultLlamaCppEndpoint {
		t.Fatalf("local settings changed: %+v", cfg.AI)
	}
}

const legacyOllamaConfigText = `db_path = "~/.gappd/legacy.sqlite"

[audio]
backend = "screencapturekit"
sample_rate = 16000

[transcription]
engine = "whisper-local"
language = "en"

[ai]
provider = "ollama"
model = "llama3.1:8b"
endpoint = "http://localhost:11434"
temperature = 0.3
managed = true
max_tokens = 4096

[ci]
enabled = false

[integrations.github]
enabled = false

[storage]
db_path = "~/.gappd/db.sqlite"
`

func legacyOllamaConfig() string {
	return legacyOllamaConfigText
}

func writeAppConfigFile(t *testing.T, home, content string) {
	t.Helper()
	configDir := filepath.Join(home, ".gappd")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func assertManagedLocalAIConfig(t *testing.T, cfg config.Config, home string) {
	t.Helper()
	if cfg.DBPath != filepath.Join(home, ".gappd", "legacy.sqlite") {
		t.Fatalf("DBPath = %q", cfg.DBPath)
	}
	if cfg.AI.Provider != config.ProviderLlamaCpp || !cfg.AI.Managed {
		t.Fatalf("AI provider/managed = %q/%v", cfg.AI.Provider, cfg.AI.Managed)
	}
	if cfg.AI.Endpoint != config.DefaultLlamaCppEndpoint || cfg.AI.Model != config.DefaultLlamaCppModel {
		t.Fatalf("AI endpoint/model = %q/%q", cfg.AI.Endpoint, cfg.AI.Model)
	}
}
