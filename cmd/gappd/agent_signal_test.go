package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const runMainEnv = "GAPPD_TEST_RUN_MAIN"

// TestMain lets a test start this binary as gappd, so it can send it a real signal.
func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// hungAgentScript ignores SIGTERM and so does the helper it starts, which also closes its output.
const hungAgentScript = `#!/bin/sh
trap '' TERM
sleep 60 >/dev/null 2>&1 &
echo "$! $$" > "$HOME/$$.tmp"
mv "$HOME/$$.tmp" "$HOME/$$.pids"
wait
`

func TestSignalStopsHungAgentProcesses(t *testing.T) {
	tests := []struct {
		name, provider string
		args           []string
	}{
		{"ai-status codex", "codex_exec", []string{"config", "ai-status", "--json"}},
		{"ai-status claude", "claude_code", []string{"config", "ai-status", "--json"}},
		{"ai-status pi", "pi_agent", []string{"config", "ai-status", "--json"}},
		{"agent-models", "pi_agent", []string{"config", "agent-models", "--json", "--agent", "pi_agent"}},
		{"use-agent", "llamacpp", []string{"config", "use-agent", "--agent", "pi_agent", "--executable", "AGENT"}},
		// The login shell hangs before any real install on this Mac is started.
		{"find-agents", "llamacpp", []string{"config", "find-agents", "--json"}},
		{"notes drain preflight", "pi_agent", []string{"processing", "drain", "--capability", "summarization", "--json"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			agent := filepath.Join(home, "agent")
			writeTestFile(t, agent, hungAgentScript, 0o700)
			settings := fmt.Sprintf("db_path = %q\n[ai]\nprovider = %q\nagent_executable = %q\n", filepath.Join(home, "gappd.db"), test.provider, agent)
			writeTestFile(t, filepath.Join(home, ".gappd", "config.toml"), settings, 0o600)
			args := append([]string{"app"}, test.args...)
			for index := range args {
				args[index] = strings.ReplaceAll(args[index], "AGENT", agent)
			}
			cmd := exec.Command(os.Args[0], args...)
			cmd.Env = []string{runMainEnv + "=1", "HOME=" + home, "SHELL=" + agent, "PATH=/usr/bin:/bin", "TMPDIR=" + home}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan struct{})
			go func() { _ = cmd.Wait(); close(exited) }()
			t.Cleanup(func() { _ = cmd.Process.Kill() })

			agents := 1
			if test.name == "find-agents" {
				agents = 3
			}
			pids := agentPIDs(t, home, agents)
			started := time.Now()
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			select {
			case <-exited:
			case <-time.After(6 * time.Second):
				t.Fatal("gappd still runs 6 s after SIGTERM")
			}
			t.Logf("gappd ended %s after SIGTERM", time.Since(started).Round(time.Millisecond))
			for _, pid := range pids {
				if !processEnds(pid) {
					t.Errorf("agent process %d still runs after gappd ended", pid)
				}
			}
		})
	}
}

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// agentPIDs waits for the fake agents and stops their processes at the end, also when gappd did not.
func agentPIDs(t *testing.T, home string, agents int) []int {
	t.Helper()
	var pids []int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		files, _ := filepath.Glob(filepath.Join(home, "*.pids"))
		if len(files) < agents {
			continue
		}
		var data strings.Builder
		for _, file := range files {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			data.Write(content)
		}
		for _, field := range strings.Fields(data.String()) {
			pid, err := strconv.Atoi(field)
			if err != nil {
				t.Fatal(err)
			}
			pids = append(pids, pid)
			t.Cleanup(func() {
				if !processEnds(pid) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			})
		}
		return pids
	}
	t.Fatal("the fake agent did not start")
	return nil
}

// processEnds waits a moment, because the system reaps an orphan just after its parent ends.
func processEnds(pid int) bool {
	for range 25 {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}
