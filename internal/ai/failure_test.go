package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// SetCompletionTimeout lets the external queue tests use a short timeout.
func SetCompletionTimeout(t *testing.T, timeout time.Duration) {
	t.Helper()
	previous := agentCompletionTimeout
	agentCompletionTimeout = timeout
	t.Cleanup(func() { agentCompletionTimeout = previous })
}

// Scripts print what the installed CLIs printed for the same failure.
func TestAgentFailuresTheUserMustFix(t *testing.T) {
	const codexEcho = "cat >&2\n"
	for _, test := range []struct {
		name, agent, script, prompt, want string
	}{
		{"slow", "pi_agent", "exec sleep 10", "", "too long"},
		{"slow Codex", "codex_exec", codexEcho + "exec sleep 10", "waiting for network\n", "too long"},
		{"Codex without network", "codex_exec", codexEcho + "echo 'ERROR: Reconnecting... waiting for network' >&2\nexec sleep 10", "", ""},
		{"Codex without network after a long prompt", "codex_exec", codexEcho + "echo 'ERROR: Reconnecting... waiting for network' >&2\nexec sleep 10", strings.Repeat("word \n", agentCaptureLimit/5), ""},
		{"Codex signed out", "codex_exec", codexEcho + "echo 'ERROR: unexpected status 401 Unauthorized: Missing bearer' >&2\nexit 1", "", "Codex is signed out"},
		{"Codex model gone", "codex_exec", codexEcho + `echo 'ERROR: {"type":"error","status":400,"error":{"message":"not supported","code":"model_not_found"}}' >&2; exit 1`, "", "Codex does not offer"},
		{"Codex model not in the ChatGPT plan", "codex_exec", codexEcho + `echo "ERROR: The 'gpt-x' model is not supported when using Codex with a ChatGPT account." >&2; exit 1`, "Transcript", "Codex does not offer"},
		{"Codex prompt about sign-in", "codex_exec", codexEcho + "echo 'ERROR: stream disconnected' >&2\nexit 1", "You: it said 401 Unauthorized, model_not_found\n", ""},
		{"slow Codex with an error in the transcript", "codex_exec", codexEcho + "exec sleep 10", "ERROR: waiting for network\n", "too long"},
		{"slow Codex with an error in a long transcript", "codex_exec", codexEcho + "exec sleep 10", strings.Repeat("ERROR: waiting for network\n", agentCaptureLimit/20), "too long"},
		{"Codex lost connection with an error in the transcript", "codex_exec", codexEcho + "echo 'ERROR: stream disconnected' >&2\nexit 1", "ERROR: 401 Unauthorized\n", ""},
		{"slow Claude that reports its stop", "claude_code", `echo '{"type":"result","subtype":"error_during_execution","is_error":true,"result":"interrupted"}'; exec sleep 10`, "", "too long"},
		{"Pi model gone", "pi_agent", `echo '404 {"type":"error","error":{"type":"not_found_error","message":"model: old"}}' >&2; exit 1`, "", "Pi does not offer"},
		{"Pi unlisted model without network", "pi_agent", `echo 'Warning: Model "new" not found for provider "x". Using custom model id.' >&2; echo 'Connection error.' >&2; exit 1`, "", ""},
		{"Pi usage limit", "pi_agent", "echo '429 rate_limit_error' >&2; exit 1", "", ""},
		{"Claude signed out", "claude_code", `echo '[{"type":"result","subtype":"success","is_error":true,"result":"Failed to authenticate: run claude auth login"}]'; exit 1`, "", "Claude Code is signed out"},
		{"Claude model gone", "claude_code", `echo '{"type":"result","subtype":"success","is_error":true,"result":"There is an issue with the selected model (old)."}'; exit 1`, "", "Claude Code does not offer"},
	} {
		t.Run(test.name, func(t *testing.T) {
			SetCompletionTimeout(t, time.Second)
			provider, err := NewAgentProvider(test.agent, fakeAgent(t, test.script), AgentSelection{})
			if err != nil {
				t.Fatal(err)
			}
			_, err = provider.Complete(context.Background(), CompletionRequest{User: test.prompt})
			if err == nil {
				t.Fatal("Complete() succeeded")
			}
			var action *UserActionError
			if found := errors.As(err, &action); found != (test.want != "") {
				t.Fatalf("user action = %v for %v", found, err)
			}
			if action != nil && !strings.Contains(action.Message, test.want) {
				t.Fatalf("message = %q, want %q", action.Message, test.want)
			}
		})
	}
}

func TestStoppedAgentIsNotASlowModel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	provider, err := NewAgentProvider("pi_agent", fakeAgent(t, "exec sleep 10"), AgentSelection{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Complete(ctx, CompletionRequest{User: "hi"})
	var action *UserActionError
	if err == nil || errors.As(err, &action) {
		t.Fatalf("Complete() error = %v", err)
	}
}

func TestSlowLocalModelNeedsTheUser(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	provider := NewOpenAICompat(server.URL, "local")
	provider.client.Timeout = 50 * time.Millisecond
	_, err := provider.Complete(context.Background(), CompletionRequest{User: "hi"})
	var action *UserActionError
	if !errors.As(err, &action) || action.Message != tooSlowMessage {
		t.Fatalf("Complete() error = %v", err)
	}
}
