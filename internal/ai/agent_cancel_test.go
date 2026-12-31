package ai

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gappd-dev/gappd/internal/config"
)

// The agent itself obeys SIGTERM. Its helper ignores it and holds no output open, so only a
// SIGKILL to the whole group ends it.
const helperAgentScript = `#!/bin/sh
(trap '' TERM; exec sleep 60) >/dev/null 2>&1 </dev/null &
echo $! > "$0.tmp"
mv "$0.tmp" "$0.pid"
wait
`

func TestCancelStopsAgentAndItsHelpers(t *testing.T) {
	tests := map[string]func(ctx context.Context, executable string) error{
		"check": func(ctx context.Context, executable string) error {
			provider, _ := NewAgentProvider(config.ProviderCodexExec, executable, AgentSelection{})
			return provider.Available(ctx)
		},
		"notes": func(ctx context.Context, executable string) error {
			provider, _ := NewAgentProvider(config.ProviderCodexExec, executable, AgentSelection{})
			_, err := provider.Complete(ctx, CompletionRequest{User: "wait"})
			return err
		},
		"draft notes": func(ctx context.Context, executable string) error {
			return claudeCodeAgent{}.streamText(ctx, newCLI(claudeCodeAgent{}, executable), AgentSelection{}, CompletionRequest{User: "wait"}, func(string) {})
		},
		"Codex models":  listModelsOf(config.ProviderCodexExec),
		"Claude models": listModelsOf(config.ProviderClaudeCode),
		"Pi models":     listModelsOf(config.ProviderPiAgent),
	}
	for name, run := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executable := writeAgentScript(t, helperAgentScript)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ended := make(chan error, 1)
			go func() { ended <- run(ctx, executable) }()
			helper := helperPID(t, executable)
			cancel()
			select {
			case err := <-ended:
				if err == nil {
					t.Fatal("a canceled call reported success")
				}
			case <-time.After(2*agentKillGrace + time.Second):
				t.Fatal("the call did not end after its context was canceled")
			}
			if !processGone(helper) {
				t.Fatalf("helper %d still runs", helper)
			}
		})
	}
}

func listModelsOf(id string) func(context.Context, string) error {
	return func(ctx context.Context, executable string) error {
		_, err := ListAgentModels(ctx, id, executable)
		return err
	}
}

func TestLoginShellLookupStopsWhatTheShellStarted(t *testing.T) {
	shell := writeAgentScript(t, helperAgentScript)
	t.Setenv("SHELL", shell)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan string, 1)
	go func() { ended <- fromLoginShell(ctx, "codex") }()
	helper := helperPID(t, shell)
	cancel()
	if path := <-ended; path != "" || !processGone(helper) {
		t.Fatalf("path = %q, helper gone = %v", path, processGone(helper))
	}
}

// The helper leaves the group and keeps writing, so the wait gives up while output still arrives.
// The race detector fails this test when the read does not share a lock with that output.
func TestCancelReadsOutputWhileADetachedHelperWrites(t *testing.T) {
	executable := writeAgentScript(t, `#!/bin/sh
/usr/bin/perl -e 'use POSIX; $| = 1; if (fork) { exit } POSIX::setsid(); open(F, ">", "$ARGV[0].tmp"); print F $$; close F; rename("$ARGV[0].tmp", "$ARGV[0].pid"); $SIG{PIPE} = "IGNORE"; for (1..2000) { print "x"; select(undef, undef, undef, 0.005) }' "$0"
exec sleep 60
`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan string, 1)
	go func() {
		output, _ := newCLI(codexAgent{}, executable).probe(ctx, "--version")
		ended <- output
	}()
	helperPID(t, executable)
	cancel()
	select {
	case <-ended:
	case <-time.After(2*agentKillGrace + time.Second):
		t.Fatal("a helper outside the group held the canceled call")
	}
}

func TestCanceledContextStartsNoAgent(t *testing.T) {
	executable := writeAgentScript(t, "#!/bin/sh\ntouch \"$0.started\"\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = ListAgentModels(ctx, config.ProviderCodexExec, executable)
	_, _ = newCLI(codexAgent{}, executable).probe(ctx, "--version")
	if _, err := os.Stat(executable + ".started"); !os.IsNotExist(err) {
		t.Fatalf("agent started after cancel: %v", err)
	}
}

func writeAgentScript(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// helperPID waits for the fake agent's helper, and stops it at the end when the code under test did not.
func helperPID(t *testing.T, executable string) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		data, err := os.ReadFile(executable + ".pid")
		if err != nil {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if !processGone(pid) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		})
		return pid
	}
	t.Fatal("the fake agent did not start")
	return 0
}

// processGone waits a moment, because the system reaps an orphan just after its parent ends.
func processGone(pid int) bool {
	for range 25 {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}
