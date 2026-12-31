package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// claudeDefaultHint prefers Sonnet: Claude Code's own default is its most
// capable everyday model, which costs more and is slower for notes.
var claudeDefaultHint = defaultHint{family: "sonnet", effort: "medium"}

var (
	claudeEffortPattern = regexp.MustCompile(`--effort <level>\s+Effort level[^(]*\(([a-z, ]+)\)`)
	claudeFlags         = []string{"--print", "--output-format", "--json-schema", "--system-prompt", "--tools", "--no-session-persistence", "--safe-mode", "--strict-mcp-config", "--verbose", "--include-partial-messages"}
)

// claudeCodeAgent runs `claude -p` with no tools and with every user
// customization off (--safe-mode), but with the user's normal sign-in.
type claudeCodeAgent struct{}

func (claudeCodeAgent) name() string    { return "Claude Code" }
func (claudeCodeAgent) command() string { return "claude" }

func (claudeCodeAgent) installPaths(home string) []string {
	paths := homePaths(home, ".local/bin/claude", ".claude/local/claude", ".npm-global/bin/claude", ".bun/bin/claude", ".volta/bin/claude")
	return append(paths, "/opt/homebrew/bin/claude", "/usr/local/bin/claude")
}

func (claudeCodeAgent) envNames() []string { return []string{"CLAUDE_CONFIG_DIR"} }

func (claudeCodeAgent) checkCLI(ctx context.Context, c cli, selection AgentSelection) error {
	help, err := c.probe(ctx, "--help")
	if err != nil {
		return fmt.Errorf("inspect Claude Code capabilities: %w", err)
	}
	flags := append([]string{}, claudeFlags...)
	if selection.Model != "" {
		flags = append(flags, "--model")
	}
	if selection.Effort != "" {
		flags = append(flags, "--effort")
	}
	return requireFlags("Claude Code", help, flags...)
}

func (claudeCodeAgent) checkSignIn(ctx context.Context, c cli) error {
	output, err := c.probe(ctx, "auth", "status", "--json")
	var status struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if err != nil || json.Unmarshal([]byte(output), &status) != nil || !status.LoggedIn {
		return fmt.Errorf("Claude Code is not signed in; run `%s auth login`", c.executable)
	}
	return nil
}

func (claudeCodeAgent) catalog(ctx context.Context, c cli) (AgentCatalog, error) {
	models, err := listClaudeModels(ctx, c)
	if ctx.Err() != nil {
		return AgentCatalog{}, ctx.Err()
	}
	if err != nil {
		if models, err = claudeAliasModels(ctx, c); err != nil {
			return AgentCatalog{}, err
		}
	}
	return newAgentCatalog(models, claudeDefaultHint), nil
}

func (claudeCodeAgent) complete(ctx context.Context, c cli, selection AgentSelection, req CompletionRequest, schema json.RawMessage) ([]byte, error) {
	cwd, cleanup, err := emptyWorkspace("Claude Code")
	if err != nil {
		return nil, err
	}
	defer cleanup()
	args := claudeArgs("json", selection, req.System)
	if len(schema) > 0 {
		args = append(args, "--json-schema", string(schema))
	}
	stdout, _, runErr := c.run(ctx, cwd, args, req.User)
	// A call out of time can still print a result when it is stopped; the time is the cause.
	if errors.Is(runErr, context.DeadlineExceeded) {
		return nil, agentFailure(ctx, c.name, "", runErr)
	}
	message, parseErr := claudeResult(stdout)
	if message != nil && (message.IsError || message.Subtype != "success") {
		return nil, agentFailure(ctx, c.name, message.Result, fmt.Errorf("Claude Code completion failed (%s)%s", message.Subtype, errorDetail([]byte(message.Result))))
	}
	if runErr != nil {
		return nil, agentFailure(ctx, c.name, "", runErr)
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if len(schema) > 0 && len(message.StructuredOutput) > 0 && string(message.StructuredOutput) != "null" {
		return message.StructuredOutput, nil
	}
	return []byte(strings.TrimSpace(message.Result)), nil
}

func claudeArgs(format string, selection AgentSelection, system string) []string {
	args := []string{"--print", "--output-format", format, "--tools", "", "--no-session-persistence", "--safe-mode", "--strict-mcp-config", "--system-prompt", system}
	if selection.Model != "" {
		args = append(args, "--model", selection.Model)
	}
	if selection.Effort != "" {
		args = append(args, "--effort", selection.Effort)
	}
	return args
}

type claudeMessage struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	IsError          bool            `json:"is_error"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

// claudeResult finds the result message. The JSON output is one result
// object, or a list of messages that ends with one.
func claudeResult(stdout []byte) (*claudeMessage, error) {
	trimmed := bytes.TrimSpace(stdout)
	var messages []claudeMessage
	if bytes.HasPrefix(trimmed, []byte("[")) {
		if err := json.Unmarshal(trimmed, &messages); err != nil {
			return nil, fmt.Errorf("Claude Code returned unreadable output")
		}
	} else {
		var message claudeMessage
		if err := json.Unmarshal(trimmed, &message); err != nil {
			return nil, fmt.Errorf("Claude Code returned unreadable output")
		}
		messages = []claudeMessage{message}
	}
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Type == "result" {
			return &messages[index], nil
		}
	}
	return nil, fmt.Errorf("Claude Code output had no result")
}
