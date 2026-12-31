package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/appprotocol"
	"github.com/gappd-dev/gappd/internal/config"
)

const (
	fakeCodexLoggedOutSuffix    = ".logged-out"
	fakeCodexIncompatibleSuffix = ".incompatible"
)

type codexStatusCase struct {
	name      string
	prepare   func(*testing.T, string)
	available bool
	errorText string
}

func TestCodexStatusSkipsProbeForLocalAI(t *testing.T) {
	cfg := config.Config{AI: config.AI{Provider: config.ProviderLlamaCpp, AgentExecutable: "/missing/codex"}}
	status := aiStatusFor(context.Background(), cfg)
	if !status.Available || status.Error != nil || status.AI.Provider != config.ProviderLlamaCpp {
		t.Fatalf("local status = %+v", status)
	}
}

func TestCodexStatusReportsHealthWithoutMutatingConfig(t *testing.T) {
	cases := []codexStatusCase{
		{name: "healthy", available: true},
		{name: "missing", prepare: removeFakeCodex, errorText: "stat Codex executable"},
		{name: "logged out", prepare: markFakeCodex(fakeCodexLoggedOutSuffix), errorText: "Codex login unavailable"},
		{name: "incompatible", prepare: markFakeCodex(fakeCodexIncompatibleSuffix), errorText: "current Codex CLI/update required"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) { assertCodexStatusCase(t, test) })
	}
}

// Config saved by an older Gappd holds the exact name of the default it used then.
func TestCodexStatusRecoversARetiredFormerDefault(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	applyAgent(&cfg, config.ProviderCodexExec, fakeCodexCommand(t), ai.AgentSelection{Model: "gpt-5.6-terra", Effort: "medium"})
	if status := aiStatusFor(context.Background(), cfg); !cfg.AI.AgentModelChosen || status.Available || status.AI.AgentModel != "gpt-5.6-terra" {
		t.Fatalf("status = %+v, want a pair picked in this version to count as chosen", status)
	}
	cfg.AI.AgentModelChosen = false
	if status := aiStatusFor(context.Background(), cfg); !status.Available || status.AI.AgentModel != "" || status.AI.AgentReasoningEffort != "" {
		t.Fatalf("status = %+v, want available and following the default", status)
	}
	cfg.AI.AgentModel = "fake-0-retired"
	status := aiStatusFor(context.Background(), cfg)
	if status.Available || status.AI.AgentModel != "fake-0-retired" || status.Error == nil || !strings.Contains(*status.Error, "does not offer your saved model") {
		t.Fatalf("status = %+v, want a clear error for a chosen model", status)
	}
}

func assertCodexStatusCase(t *testing.T, test codexStatusCase) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	executable := fakeCodexCommand(t)
	saveCodexTestConfig(t, executable)
	before := readConfigBytes(t, home)
	if test.prepare != nil {
		test.prepare(t, executable)
	}
	status := executeCodexStatus(t)
	assertCodexStatus(t, status.Available, status.Error, test)
	if status.AI.Provider != config.ProviderCodexExec || status.AI.AgentExecutable != executable {
		t.Fatalf("status config = %+v", status.AI)
	}
	assertCodexConfigUnchanged(t, home, before, executable)
}

func executeCodexStatus(t *testing.T) appprotocol.AIStatusResponse {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = writer
	cmd := appConfigAIStatusCmd()
	cmd.SetArgs([]string{"--json"})
	executeErr := cmd.Execute()
	os.Stdout = original
	_ = writer.Close()
	output, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if executeErr != nil || readErr != nil {
		t.Fatalf("ai-status command = %v, read = %v", executeErr, readErr)
	}
	var status appprotocol.AIStatusResponse
	if err := json.Unmarshal(output, &status); err != nil {
		t.Fatalf("decode status %q: %v", output, err)
	}
	return status
}

func saveCodexTestConfig(t *testing.T, executable string) {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	applyAgent(&cfg, config.ProviderCodexExec, executable, ai.AgentSelection{Model: "fake-1-alder", Effort: "medium"})
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
}

func assertCodexStatus(t *testing.T, available bool, statusError *string, test codexStatusCase) {
	t.Helper()
	if available != test.available {
		t.Fatalf("available = %v, want %v", available, test.available)
	}
	if test.errorText == "" && statusError != nil {
		t.Fatalf("error = %q, want nil", *statusError)
	}
	if test.errorText != "" && (statusError == nil || !strings.Contains(*statusError, test.errorText)) {
		t.Fatalf("error = %v, want containing %q", statusError, test.errorText)
	}
}

func assertCodexConfigUnchanged(t *testing.T, home string, before []byte, executable string) {
	t.Helper()
	after := readConfigBytes(t, home)
	if string(after) != string(before) {
		t.Fatalf("config changed during health check\nbefore:\n%s\nafter:\n%s", before, after)
	}
	cfg, err := config.Load()
	if err != nil || cfg.AI.Provider != config.ProviderCodexExec || cfg.AI.AgentExecutable != executable {
		t.Fatalf("saved provider = %+v, %v", cfg.AI, err)
	}
}

func readConfigBytes(t *testing.T, home string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, ".gappd", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func removeFakeCodex(t *testing.T, executable string) {
	t.Helper()
	if err := os.Remove(executable); err != nil {
		t.Fatal(err)
	}
}

func markFakeCodex(suffix string) func(*testing.T, string) {
	return func(t *testing.T, executable string) {
		t.Helper()
		if err := os.WriteFile(executable+suffix, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

const fakeCodexCatalogLine = `{"method":"fake/status"}
{"id":2,"result":{"data":[{"id":"fake-1-alder","model":"fake-1-alder","displayName":"Fake-1-Alder","defaultReasoningEffort":"medium","hidden":false,"isDefault":false,"supportedReasoningEfforts":[{"reasoningEffort":"low","description":"Fast"},{"reasoningEffort":"medium","description":"Balanced"},{"reasoningEffort":"high","description":"Deep"}]},{"id":"fake-2-maple","model":"fake-2-maple","displayName":"Fake-2-Maple","defaultReasoningEffort":"medium","hidden":false,"isDefault":true,"supportedReasoningEfforts":[{"reasoningEffort":"medium","description":"Balanced"}]}]}}`

var fakeCodexCommandScript = `#!/bin/sh
if [ "$*" = "--version" ]; then echo version; exit 0; fi
if [ "$*" = "--help" ]; then
  [ -f "$0.incompatible" ] && echo outdated || echo --config
  exit 0
fi
if [ "$*" = "exec --help" ]; then
  echo '--ephemeral --sandbox --skip-git-repo-check --ignore-user-config --ignore-rules --output-last-message --output-schema --model'
  exit 0
fi
if [ "$*" = "login status" ]; then
  [ -f "$0.logged-out" ] && exit 1
  echo 'Logged in'; exit 0
fi
if [ "$*" = "app-server --stdio" ]; then
  while IFS= read -r line; do
    case "$line" in
      *'"method":"initialize"'*) printf '%s\n' '{"id":1,"result":{"userAgent":"fake-codex"}}' ;;
      *'"method":"model/list"'*) printf '%s\n' '` + fakeCodexCatalogLine + `' ;;
    esac
  done
  exit 0
fi
exit 9
`

func fakeCodexCommand(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte(fakeCodexCommandScript), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}
