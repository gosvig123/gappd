package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// claudeListRequest is the control request that Anthropic's Agent SDK sends
// for supportedModels(). Claude Code answers it without a sign-in, a model
// call, or tokens.
const claudeListRequest = `{"type":"control_request","request_id":"gappd","request":{"subtype":"initialize"}}` + "\n"

// claudeDefaultValue is the list entry that names Claude Code's own default.
// It repeats a model that the list also shows by name.
const claudeDefaultValue = "default"

// claudeAliases are the family aliases Claude Code documents. Each one runs
// the newest model of its family. They join the list when it shows a family only
// by a longer name, and stand in when there is no list.
var claudeAliases = []string{"sonnet", "opus", "fable", "haiku"}

type claudeListedModel struct {
	Value         string   `json:"value"`
	ResolvedModel string   `json:"resolvedModel"`
	DisplayName   string   `json:"displayName"`
	Efforts       []string `json:"supportedEffortLevels"`
}

type claudeListMessage struct {
	Type     string `json:"type"`
	Response struct {
		Response struct {
			Models []claudeListedModel `json:"models"`
		} `json:"response"`
	} `json:"response"`
}

// listClaudeModels reads the models that the installed Claude Code offers.
func listClaudeModels(ctx context.Context, c cli) ([]AgentModel, error) {
	cwd, cleanup, err := emptyWorkspace("Claude Code")
	if err != nil {
		return nil, err
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(ctx, agentProbeTimeout)
	defer cancel()
	args := []string{"--print", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--tools", "", "--no-session-persistence", "--safe-mode", "--strict-mcp-config"}
	stdout, _, err := c.run(ctx, cwd, args, claudeListRequest)
	if err != nil {
		return nil, err
	}
	models := parseClaudeModels(stdout)
	if len(models) == 0 {
		return nil, fmt.Errorf("Claude Code did not list its models")
	}
	return models, nil
}

func parseClaudeModels(stdout []byte) []AgentModel {
	lines := bufio.NewScanner(bytes.NewReader(stdout))
	lines.Buffer(nil, agentResultLimit+1)
	for lines.Scan() {
		var message claudeListMessage
		if json.Unmarshal(lines.Bytes(), &message) == nil && message.Type == "control_response" {
			return convertClaudeModels(message.Response.Response.Models)
		}
	}
	return nil
}

func convertClaudeModels(listed []claudeListedModel) []AgentModel {
	ids := map[string]bool{}
	ownDefault := ""
	for _, entry := range listed {
		ids[entry.Value] = true
		if entry.Value == claudeDefaultValue {
			ownDefault = entry.ResolvedModel
		}
	}
	var models []AgentModel
	for _, entry := range listed {
		if entry.Value == "" || entry.Value == claudeDefaultValue {
			continue
		}
		model := AgentModel{ID: entry.Value, ResolvedID: entry.ResolvedModel, DisplayName: entry.DisplayName, ReasoningEfforts: entry.Efforts}
		if model.DisplayName == "" {
			model.DisplayName = model.ID
		}
		model.IsDefault = ownDefault != "" && entry.ResolvedModel == ownDefault
		model.DefaultReasoningEffort = defaultEffort(&model, claudeDefaultHint.effort)
		if alias := claudeAlias(entry.Value); alias != "" && !ids[alias] {
			ids[alias] = true
			family := model
			family.ID, family.DisplayName = alias, claudeAliasName(alias)
			models = append(models, family)
		}
		models = append(models, model)
	}
	return models
}

// claudeAlias returns the documented alias for a listed name such as
// "opus[1m]" or "claude-fable-5-2", or "" for a family without one.
func claudeAlias(value string) string {
	index := slices.IndexFunc(claudeAliases, func(alias string) bool { return inFamily(value, alias) })
	if index < 0 {
		return ""
	}
	return claudeAliases[index]
}

func claudeAliasName(alias string) string {
	return strings.ToUpper(alias[:1]) + alias[1:]
}

// claudeAliasModels stands in for a Claude Code that does not answer the list
// request. Its --help names the effort levels.
func claudeAliasModels(ctx context.Context, c cli) ([]AgentModel, error) {
	help, err := c.probe(ctx, "--help")
	if err != nil {
		return nil, fmt.Errorf("inspect Claude Code capabilities: %w", err)
	}
	efforts := claudeEfforts(help)
	if len(efforts) == 0 {
		return nil, fmt.Errorf("Claude Code executable lacks the --effort capability; current Claude Code CLI/update required")
	}
	models := make([]AgentModel, len(claudeAliases))
	for index, alias := range claudeAliases {
		models[index] = AgentModel{ID: alias, DisplayName: claudeAliasName(alias), ReasoningEfforts: efforts}
		models[index].DefaultReasoningEffort = defaultEffort(&models[index], claudeDefaultHint.effort)
	}
	return models, nil
}

func claudeEfforts(help string) []string {
	match := claudeEffortPattern.FindStringSubmatch(help)
	if match == nil {
		return nil
	}
	var efforts []string
	for _, effort := range strings.Split(match[1], ",") {
		if effort = strings.TrimSpace(effort); effort != "" {
			efforts = append(efforts, effort)
		}
	}
	return efforts
}
