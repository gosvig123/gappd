package ai

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/gappd-dev/gappd/internal/config"
)

func modelIDs(catalog AgentCatalog) []string {
	ids := make([]string, len(catalog.Models))
	for index, model := range catalog.Models {
		ids[index] = model.ID
	}
	return ids
}

func fakeClaude(t *testing.T, answer string) cli {
	t.Helper()
	script := `#!/bin/sh
if [ "$1" = "--help" ]; then echo '  --effort <level>   Effort level for the session (low, medium, high)'; exit 0; fi
read -r line
case "$line" in *'"subtype":"initialize"'*) ;; *) exit 2 ;; esac
` + answer + "\n"
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return newCLI(claudeCodeAgent{}, path)
}

func TestClaudeCatalogKeepsListedNamesAndAddsTheirAliases(t *testing.T) {
	c := fakeClaude(t, `printf '%s\n' '{"type":"system","subtype":"ui"}' '{"type":"control_response","response":{"subtype":"success","response":{"models":[`+
		`{"value":"default","resolvedModel":"claude-willow-9","displayName":"Default"},`+
		`{"value":"claude-willow-9","resolvedModel":"claude-willow-9","displayName":"Willow","supportedEffortLevels":["low","medium"]},`+
		`{"value":"opus[1m]","resolvedModel":"claude-opus-99[1m]","displayName":"Opus (1M context)","supportedEffortLevels":["low","medium"]},`+
		`{"value":"claude-fable-99","resolvedModel":"claude-fable-99","displayName":"Fable","supportedEffortLevels":["high"]},`+
		`{"value":"haiku","resolvedModel":"claude-haiku-99","displayName":"Haiku"}]}}}'`)
	catalog, err := claudeCodeAgent{}.catalog(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := modelIDs(catalog), []string{"claude-willow-9", "opus", "opus[1m]", "fable", "claude-fable-99", "haiku"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
	// Sonnet is gone here, so the default is the one Claude Code names.
	if catalog.DefaultModel != "claude-willow-9" || catalog.DefaultReasoningEffort != "medium" {
		t.Fatalf("default = %s/%s", catalog.DefaultModel, catalog.DefaultReasoningEffort)
	}
	if efforts := catalog.Models[5].ReasoningEfforts; len(efforts) != 0 {
		t.Fatalf("haiku efforts = %v, want none", efforts)
	}
}

func TestClaudeCatalogFallsBackToAliasesWithoutAList(t *testing.T) {
	for name, answer := range map[string]string{"fails": "exit 1", "other output": "echo hello"} {
		t.Run(name, func(t *testing.T) {
			catalog, err := claudeCodeAgent{}.catalog(context.Background(), fakeClaude(t, answer))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(modelIDs(catalog), claudeAliases) {
				t.Fatalf("models = %v, want %v", modelIDs(catalog), claudeAliases)
			}
			if catalog.DefaultModel != claudeDefaultHint.family || catalog.DefaultReasoningEffort != claudeDefaultHint.effort {
				t.Fatalf("default = %s/%s", catalog.DefaultModel, catalog.DefaultReasoningEffort)
			}
		})
	}
}

// Claude Code lists a model by its alias while the alias points to it, and by its ID otherwise.
func TestSavedClaudeIDStaysAvailableWhenListedByItsAlias(t *testing.T) {
	models := convertClaudeModels([]claudeListedModel{
		{Value: "opus", ResolvedModel: "claude-opus-98", Efforts: []string{"high"}},
		{Value: "sonnet", ResolvedModel: "claude-sonnet-98", Efforts: []string{"high"}},
	})
	catalog := newAgentCatalog(models, claudeDefaultHint)
	for _, saved := range []string{"claude-opus-98", "claude-opus-98[1m]"} {
		selection, err := ResolveAgentSelection(config.ProviderClaudeCode, catalog, saved, "high")
		if err != nil || selection.Model != saved {
			t.Fatalf("%s = %+v, %v", saved, selection, err)
		}
		if got, want := modelIDs(catalog.WithSavedModel(saved)), []string{"opus", "sonnet", saved}; !reflect.DeepEqual(got, want) {
			t.Fatalf("models for Settings = %v, want %v", got, want)
		}
	}
	if selection, err := ResolveAgentSelection(config.ProviderClaudeCode, catalog, "claude-opus-97", "high"); err == nil {
		t.Fatalf("an older version was replaced: %+v", selection)
	}
	if got := catalog.WithSavedModel("claude-opus-97"); len(got.Models) != 2 {
		t.Fatalf("a retired model is shown as available: %v", modelIDs(got))
	}
}
