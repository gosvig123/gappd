package ai

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Lines below are from real CLI runs, cut to the fields around the parsed ones.
const piDraftOutput = `{"type":"session","version":3}
{"type":"message_start","message":{"role":"system","content":[{"type":"text","text":"SECRET PROMPT"}]}}
{"type":"message_start","message":{"role":"user","content":[{"type":"text","text":"SECRET PROMPT"}]}}
{"type":"message_start","message":{"role":"assistant","content":[],"stopReason":"pending"}}
{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"lost"}}
{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error"}}
{"type":"message_start","message":{"role":"assistant","content":[],"stopReason":"pending"}}
{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","contentIndex":0,"delta":"hmm"}}
{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":1,"delta":"## Pilot "}}
{"type":"message_update","assistantMessageEvent":{"type":"text_delta","contentIndex":1,"delta":"review"}}
{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"## Pilot review"}],"stopReason":"stop"}}
{"type":"agent_end","messages":[]}`

const claudeDraftOutput = `{"type":"system","subtype":"ui_invalidate","event":"ui.render"}
{"type":"system","subtype":"init","tools":[],"mcp_servers":[]}
{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_1","role":"assistant","content":[]}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"## Pilot "}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"review"}},"parent_tool_use_id":null}
{"type":"assistant","message":{"id":"msg_1","role":"assistant","content":[{"type":"text","text":"## Pilot review"}]}}
{"type":"result","subtype":"success","is_error":false,"result":"## Pilot review"}`

func fakeAgent(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(path, []byte("#!/bin/bash\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func draftTexts(a agent, executable string, selection AgentSelection) ([]string, error) {
	var texts []string
	err := a.streamText(context.Background(), newCLI(a, executable), selection, CompletionRequest{System: "SYSTEM", User: "SECRET PROMPT"},
		func(text string) { texts = append(texts, text) })
	return texts, err
}

func printing(output string) string { return "cat >/dev/null\ncat <<'EOF'\n" + output + "\nEOF\n" }

func TestLineAgentsStreamTheAnswerAsItGrows(t *testing.T) {
	for _, test := range []struct {
		name, output string
		agent        agent
		want         []string
	}{
		{"Pi keeps only the reply after a retry", piDraftOutput, piAgent{}, []string{"lost", "## Pilot ", "## Pilot review"}},
		{"Claude Code", claudeDraftOutput, claudeCodeAgent{}, []string{"## Pilot ", "## Pilot review"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			texts, err := draftTexts(test.agent, fakeAgent(t, printing(test.output)), AgentSelection{})
			if err != nil || !slices.Equal(texts, test.want) {
				t.Fatalf("texts = %q, %v", texts, err)
			}
		})
	}
}

func TestLineAgentsReportAnIncompleteDraftWithoutThePrompt(t *testing.T) {
	for _, test := range []struct {
		name, script string
		agent        agent
	}{
		{"Pi error reply", printing(strings.ReplaceAll(piDraftOutput, `"stopReason":"stop"`, `"stopReason":"error","errorMessage":"SECRET PROMPT"`)), piAgent{}},
		{"Pi crash", printing(`{"type":"message_start","message":{"role":"user","content":"SECRET PROMPT"}}`) + "echo SECRET PROMPT >&2\nexit 1\n", piAgent{}},
		{"Claude Code error result", printing(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"SECRET PROMPT"}`), claudeCodeAgent{}},
		{"Claude Code without a result", printing(`{"type":"system","subtype":"init"}`), claudeCodeAgent{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := draftTexts(test.agent, fakeAgent(t, test.script), AgentSelection{})
			if err == nil || strings.Contains(err.Error(), "SECRET") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

// codexServer answers the four requests of a draft, records them, and prints events after the turn starts.
func codexServer(record, config, events string) string {
	return `requests=0
while IFS= read -r line; do
  printf '%s\n' "$line" >> '` + record + `'
  case "$line" in *'"id":'*) ;; *) continue ;; esac
  requests=$((requests+1))
  case $requests in
    1) echo '{"id":1,"result":{}}' ;;
    2) echo '{"id":2,"result":{"config":` + config + `}}' ;;
    3) echo '{"method":"thread/started","params":{}}'; echo '{"id":3,"result":{"thread":{"id":"thread-1"}}}' ;;
    4) echo '{"id":4,"result":{"turn":{"id":"turn-1"}}}'
cat <<'EOF'
` + events + `
EOF
    ;;
  esac
done
`
}

const codexDraftEvents = `{"method":"item/started","params":{"item":{"type":"userMessage","id":"u"}}}
{"method":"item/started","params":{"item":{"type":"reasoning","id":"r"}}}
{"method":"item/started","params":{"item":{"type":"agentMessage","id":"c","phase":"commentary"}}}
{"method":"item/agentMessage/delta","params":{"itemId":"c","delta":"Working on it"}}
{"method":"item/started","params":{"item":{"type":"agentMessage","id":"m","phase":"final_answer"}}}
{"method":"item/agentMessage/delta","params":{"itemId":"m","delta":"## Pilot "}}
{"method":"item/agentMessage/delta","params":{"itemId":"m","delta":"review"}}
{"method":"turn/completed","params":{"turn":{"status":"completed"}}}`

func TestCodexStreamsAnIsolatedTurn(t *testing.T) {
	record := filepath.Join(t.TempDir(), "requests")
	server := codexServer(record, `{"mcp_servers":{"private-notes":{"enabled":true}}}`, codexDraftEvents)
	argsFile := filepath.Join(t.TempDir(), "args")
	texts, err := draftTexts(codexAgent{}, fakeAgent(t, "echo \"$@\" > '"+argsFile+"'\n"+server), AgentSelection{Model: "gpt-6.1-terra", Effort: "low"})
	if err != nil || !slices.Equal(texts, []string{"## Pilot ", "## Pilot review"}) {
		t.Fatalf("texts = %q, %v", texts, err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil || !strings.Contains(string(args), "otel.log_user_prompt=false") || !strings.Contains(string(args), `otel.exporter="none"`) {
		t.Fatalf("args = %s, %v: the user's telemetry can receive the transcript", args, err)
	}
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	var thread, turn map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var request struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			t.Fatal(err)
		}
		switch request.Method {
		case "thread/start":
			thread = request.Params
		case "turn/start":
			turn = request.Params
		}
	}
	config := thread["config"].(map[string]any)
	if thread["ephemeral"] != true || thread["sandbox"] != "read-only" || thread["approvalPolicy"] != "never" || thread["model"] != "gpt-6.1-terra" {
		t.Fatalf("thread = %v", thread)
	}
	features := config["features"].(map[string]any)
	server1 := config["mcp_servers"].(map[string]any)["private-notes"].(map[string]any)
	if config["web_search"] != "disabled" || features["shell_tool"] != false || features["memories"] != false || server1["enabled"] != false {
		t.Fatalf("config = %v", config)
	}
	if turn["effort"] != "low" || turn["threadId"] != "thread-1" {
		t.Fatalf("turn = %v", turn)
	}
}

func TestCodexEndsADraftThatDoesMoreThanWrite(t *testing.T) {
	for name, test := range map[string]struct{ config, events string }{
		"tool call":       {`{}`, `{"method":"item/started","params":{"item":{"type":"mcpToolCall","id":"x"}}}`},
		"approval":        {`{}`, `{"id":9,"method":"item/commandExecution/requestApproval","params":{"command":"SECRET PROMPT"}}`},
		"failed turn":     {`{}`, `{"method":"turn/completed","params":{"turn":{"status":"failed","error":{"message":"SECRET PROMPT"}}}}`},
		"refused turn":    {`{}`, `{"id":4,"error":{"message":"SECRET PROMPT"}}`},
		"custom endpoint": {`{"openai_base_url":"http://example.test"}`, codexDraftEvents},
	} {
		t.Run(name, func(t *testing.T) {
			server := codexServer(filepath.Join(t.TempDir(), "requests"), test.config, test.events)
			_, err := draftTexts(codexAgent{}, fakeAgent(t, server), AgentSelection{})
			if err == nil || strings.Contains(err.Error(), "SECRET") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestCanceledDraftStopsTheAgent(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	executable := fakeAgent(t, "echo $$ > '"+pidFile+"'\ncat >/dev/null\necho '{\"type\":\"message_start\",\"message\":{\"role\":\"assistant\"}}'\necho '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"hi\"}}'\nsleep 60\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := time.Now()
	err := piAgent{}.streamText(ctx, newCLI(piAgent{}, executable), AgentSelection{}, CompletionRequest{}, func(string) { cancel() })
	if err == nil || time.Since(started) > 10*time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(started))
	}
}

// A helper can ignore SIGTERM, or leave the process group and keep the output open.
func TestCanceledDraftStopsHelpersAndNeverWaitsForThem(t *testing.T) {
	const events = "cat >/dev/null\necho '{\"type\":\"message_start\",\"message\":{\"role\":\"assistant\"}}'\necho '{\"type\":\"message_update\",\"assistantMessageEvent\":{\"type\":\"text_delta\",\"delta\":\"hi\"}}'\nwait\n"
	run := func(t *testing.T, helper string) int {
		pidFile := filepath.Join(t.TempDir(), "pid")
		executable := fakeAgent(t, helper+" &\nwhile [ ! -s '"+pidFile+"' ]; do sleep 0.01; done\n"+events)
		script, err := os.ReadFile(executable)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(executable, []byte(strings.ReplaceAll(string(script), "PIDFILE", pidFile)), 0o755); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := time.Now()
		err = piAgent{}.streamText(ctx, newCLI(piAgent{}, executable), AgentSelection{}, CompletionRequest{}, func(string) { cancel() })
		if err == nil || time.Since(started) > 10*time.Second {
			t.Fatalf("err = %v after %s", err, time.Since(started))
		}
		data, err := os.ReadFile(pidFile)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		return pid
	}
	t.Run("ignores SIGTERM", func(t *testing.T) {
		pid := run(t, `/usr/bin/perl -e '$SIG{TERM}="IGNORE"; open(F,">PIDFILE"); print F $$; close F; sleep 60' >/dev/null 2>&1`)
		for deadline := time.Now().Add(2 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the helper still runs")
			}
		}
	})
	t.Run("holds the output in its own session", func(t *testing.T) {
		run(t, `/usr/bin/perl -MPOSIX -e 'POSIX::setsid(); open(F,">PIDFILE"); print F $$; close F; sleep 60'`)
	})
}

func TestDraftEffortPrefersLittleReasoning(t *testing.T) {
	catalog := AgentCatalog{Models: []AgentModel{
		{ID: "pi", ReasoningEfforts: []string{"off", "minimal", "low", "high"}},
		{ID: "codex", ReasoningEfforts: []string{"low", "medium"}},
		{ID: "deep", ReasoningEfforts: []string{"high"}},
		{ID: "plain"},
	}}
	for model, want := range map[string]string{"pi": "off", "codex": "low", "deep": "", "plain": "", "missing": ""} {
		if got := WithDraftEffort(catalog, AgentSelection{Model: model, Effort: "high"}).DraftEffort; got != want {
			t.Errorf("%s draft effort = %q, want %q", model, got, want)
		}
	}
}

func TestPipelineDraftSendsTheLastTextAndSkipsLocalAI(t *testing.T) {
	executable := fakeAgent(t, printing(piDraftOutput))
	provider := &AgentProvider{agent: piAgent{}, cli: newCLI(piAgent{}, executable)}
	var last string
	if err := NewPipeline(provider, 0).StreamDraft(context.Background(), "You: hi", RunOptions{}, func(text string) { last = text }); err != nil || last != "## Pilot review" {
		t.Fatalf("last = %q, %v", last, err)
	}
	called := false
	if err := NewPipeline(NewOpenAICompat("http://127.0.0.1:1", "m"), 0).StreamDraft(context.Background(), "You: hi", RunOptions{}, func(string) { called = true }); err != nil || called {
		t.Fatalf("Local AI draft called = %v, %v", called, err)
	}
}
