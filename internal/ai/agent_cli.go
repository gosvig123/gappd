package ai

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gappd-dev/gappd/internal/processgroup"
)

const (
	agentCaptureLimit = 256 * 1024
	agentResultLimit  = 2 * 1024 * 1024
	agentErrorDetail  = 300
)

var (
	agentProbeTimeout = 15 * time.Second
	// One call, not the whole Meeting. Measured whole Meetings take under a minute with a fast
	// model, and the slowest single call that still gave notes took 6.7 minutes. Calls that ran
	// past 10 minutes were not seen to finish, so a longer wait only delays the message.
	agentCompletionTimeout = 10 * time.Minute
	agentKillGrace         = 2 * time.Second
)

// agentFallbackPath holds where installers put tools that agent scripts call,
// such as node. A Mac app does not inherit the user's shell PATH.
var agentFallbackPath = []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// cli runs one agent executable with a minimal environment.
type cli struct {
	name       string
	executable string
	envNames   []string
}

func newCLI(a agent, executable string) cli {
	return cli{name: a.name(), executable: strings.TrimSpace(executable), envNames: a.envNames()}
}

// probe runs a short read-only command and returns its combined output.
func (c cli) probe(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, agentProbeTimeout)
	defer cancel()
	cmd := c.command("", args...)
	output := cappedWriter{remaining: agentCaptureLimit}
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := startAndWait(ctx, cmd); err != nil {
		return string(output.bytes()), err
	}
	return string(output.bytes()), nil
}

// run sends prompt on stdin in dir and returns stdout and stderr. The error
// does not quote either, because some agents echo the prompt there; each agent
// adds only detail it knows is safe.
func (c cli) run(ctx context.Context, dir string, args []string, prompt string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, agentCompletionTimeout)
	defer cancel()
	cmd := c.command(dir, args...)
	cmd.Stdin = strings.NewReader(prompt)
	stdout := cappedWriter{remaining: agentResultLimit + 1}
	// The reason of a failure comes last, and Codex echoes the whole prompt before it.
	stderr := tailWriter{limit: agentCaptureLimit}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := startAndWait(ctx, cmd); err != nil {
		return stdout.bytes(), stderr.bytes(), fmt.Errorf("%s completion failed: %w", c.name, err)
	}
	result := stdout.bytes()
	if len(result) > agentResultLimit {
		return nil, nil, fmt.Errorf("%s result exceeds %d bytes", c.name, agentResultLimit)
	}
	return result, stderr.bytes(), nil
}

func (c cli) command(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command(c.executable, args...)
	cmd.Dir = dir
	cmd.Env = agentEnvironment(os.Environ(), c.envNames, c.executable)
	processgroup.Configure(cmd)
	return cmd
}

// emptyWorkspace makes a private empty directory, so no project files or
// instructions reach the agent.
func emptyWorkspace(name string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "gappd-agent-*")
	if err != nil {
		return "", nil, fmt.Errorf("create %s workspace: %w", name, err)
	}
	cwd := filepath.Join(dir, "workspace")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		os.RemoveAll(dir)
		return "", nil, fmt.Errorf("create empty %s workspace: %w", name, err)
	}
	return cwd, func() { os.RemoveAll(dir) }, nil
}

// errorDetail quotes the end of the first non-empty output for an error.
func errorDetail(outputs ...[]byte) string {
	for _, output := range outputs {
		text := strings.TrimSpace(string(output))
		if text == "" {
			continue
		}
		if len(text) > agentErrorDetail {
			text = "…" + text[len(text)-agentErrorDetail:]
		}
		return ": " + text
	}
	return ""
}

func startAndWait(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start process: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stopProcess(cmd, done)
		return ctx.Err()
	}
}

// stopProcess ends the agent and every process it started in its group.
func stopProcess(cmd *exec.Cmd, done <-chan error) {
	if errors.Is(processgroup.Signal(cmd, syscall.SIGTERM), syscall.ESRCH) {
		// The group is gone, so its number can belong to another group soon. Something that left it
		// can still hold the output open.
		_ = waitForProcess(done, agentKillGrace)
		return
	}
	exited := waitForProcess(done, agentKillGrace)
	// Also after the agent itself exits, because a helper it started can ignore SIGTERM.
	_ = processgroup.Signal(cmd, syscall.SIGKILL)
	if !exited {
		_ = waitForProcess(done, agentKillGrace)
	}
}

func waitForProcess(done <-chan error, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

// agentEnvironment keeps only what an agent needs to find its sign-in and
// network settings. API keys and unrelated secrets stay out.
func agentEnvironment(source, extra []string, executable string) []string {
	allowed := make([]string, 0, len(source)+1)
	inheritedPath := ""
	for _, entry := range source {
		name, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		if name == "PATH" {
			inheritedPath = value
			continue
		}
		if agentEnvironmentAllowed(name, extra) {
			allowed = append(allowed, entry)
		}
	}
	return append(allowed, "PATH="+agentPath(executable, inheritedPath))
}

// agentPath puts the executable's own directories first, so a script agent
// finds the node install it was made with.
func agentPath(executable, inherited string) string {
	dirs := []string{filepath.Dir(executable)}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		dirs = append(dirs, filepath.Dir(resolved))
	}
	dirs = append(dirs, filepath.SplitList(inherited)...)
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local/bin"))
	}
	dirs = append(dirs, agentFallbackPath...)
	seen := map[string]bool{}
	unique := dirs[:0]
	for _, dir := range dirs {
		if dir != "" && !seen[dir] {
			seen[dir] = true
			unique = append(unique, dir)
		}
	}
	return strings.Join(unique, string(filepath.ListSeparator))
}

func agentEnvironmentAllowed(name string, extra []string) bool {
	if strings.HasPrefix(name, "LC_") {
		return true
	}
	for _, allowed := range extra {
		if name == allowed {
			return true
		}
	}
	switch name {
	case "HOME", "USER", "LOGNAME", "TMPDIR", "LANG",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy":
		return true
	default:
		return false
	}
}

// ValidateAgentExecutable reports whether path is an executable file the
// named agent can start.
func ValidateAgentExecutable(id, path string) error {
	return validateExecutable(AgentName(id), path)
}

func validateExecutable(name, path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("%s executable path must be absolute", name)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat %s executable %s: %w", name, path, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("%s executable %s is not an executable file", name, path)
	}
	return nil
}

// tailWriter keeps the last limit bytes, with a lock for the same reason as cappedWriter.
type tailWriter struct {
	mu    sync.Mutex
	data  []byte
	limit int
}

func (w *tailWriter) bytes() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return bytes.Clone(w.data)
}

func (w *tailWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.data = append(w.data, data...)
	if extra := len(w.data) - w.limit; extra > 0 {
		w.data = append(w.data[:0], w.data[extra:]...)
	}
	return len(data), nil
}

// cappedWriter keeps the first output. A process that left the agent's group can still write after
// the wait for the agent gave up, so reads and writes share a lock.
type cappedWriter struct {
	mu        sync.Mutex
	data      bytes.Buffer
	remaining int
}

func (w *cappedWriter) bytes() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return bytes.Clone(w.data.Bytes())
}

func (w *cappedWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.remaining > 0 {
		keep := len(data)
		if keep > w.remaining {
			keep = w.remaining
		}
		_, _ = w.data.Write(data[:keep])
		w.remaining -= keep
	}
	return len(data), nil
}
