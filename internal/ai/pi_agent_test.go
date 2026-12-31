package ai

import "testing"

func TestParsePiModelsReadsTheTable(t *testing.T) {
	output := "provider       model                       context  max-out  thinking  images\n" +
		"claude-bridge  fake-3-elm              1M       128K     yes       yes   \n" +
		"openai-codex   fake-1-dogwood                400K     128K     no        yes   \n"
	models := parsePiModels(output, []string{"low", "high"})
	if len(models) != 2 {
		t.Fatalf("models = %+v, want 2", models)
	}
	if models[0].ID != "claude-bridge/fake-3-elm" || len(models[0].ReasoningEfforts) != 2 {
		t.Fatalf("first model = %+v", models[0])
	}
	if models[0].ContextTokens != 1_000_000 {
		t.Fatalf("first model context = %d, want 1000000", models[0].ContextTokens)
	}
	if models[1].ID != "openai-codex/fake-1-dogwood" || models[1].ReasoningEfforts != nil || models[1].ContextTokens != 400_000 {
		t.Fatalf("second model = %+v", models[1])
	}
}

func TestParsePiModelsIgnoresTheSignedOutMessage(t *testing.T) {
	output := "No models available. Use /login to log into a provider via OAuth or API key. See:\n" +
		"  /Users/someone/.pi/agent/npm/node_modules/@earendil-works/pi-coding-agent/docs/providers.md\n" +
		"  /Users/someone/.pi/agent/npm/node_modules/@earendil-works/pi-coding-agent/docs/models.md\n"
	if models := parsePiModels(output, nil); len(models) != 0 {
		t.Fatalf("models = %+v, want none", models)
	}
}
