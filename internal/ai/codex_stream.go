package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// codexDisabledFeatures are features that add tools, user content, or saved
// state to a turn. An install ignores the names it does not know.
var codexDisabledFeatures = []string{
	"shell_tool", "unified_exec", "apps", "plugins", "remote_plugin", "memories", "hooks", "goals",
	"multi_agent", "multi_agent_v2", "image_generation", "browser_use", "computer_use", "tool_suggest",
	"skill_search", "view_image", "sleep_tool", "code_mode", "code_mode_host", "workspace_dependencies",
}

// codexServerArgs also turns off the user's own Codex telemetry, which starts
// with the server, before a thread, and can send prompts to their collector.
var codexServerArgs = []string{
	"--config", "otel.log_user_prompt=false",
	"--config", `otel.exporter="none"`,
	"--config", `otel.trace_exporter="none"`,
	"--config", `otel.metrics_exporter="none"`,
	"app-server", "--stdio",
}

// streamText runs one turn through `codex app-server`, because `codex exec`
// reports an answer only when it is complete. The app server has no
// --ignore-user-config, so the thread turns off everything the user's Codex
// setup would add: MCP servers, plugins, memories, skills, hooks, and rules.
// Like `codex exec`, it still reads the user's global AGENTS.md.
func (codexAgent) streamText(ctx context.Context, c cli, selection AgentSelection, req CompletionRequest, onText func(string)) error {
	cwd, cleanup, err := emptyWorkspace("Codex")
	if err != nil {
		return err
	}
	defer cleanup()
	stream, err := c.openStream(ctx, cwd, codexServerArgs, nil)
	if err != nil {
		return err
	}
	defer stream.close()
	turn := &codexTurn{stream: stream, onText: onText}
	return turn.run(cwd, selection, req)
}

// codexTurn is one app-server conversation: a few requests, then events.
type codexTurn struct {
	stream *agentStream
	onText func(string)
	lastID int
	answer strings.Builder
	// item is the agent message being read. A later message replaces it.
	item string
	// commentary holds progress messages, which are not part of the notes.
	commentary map[string]bool
}

type codexEvent struct {
	ID     *json.RawMessage `json:"id"`
	Method string           `json:"method"`
	Result json.RawMessage  `json:"result"`
	Error  json.RawMessage  `json:"error"`
	Params struct {
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
		Item   struct {
			ID    string `json:"id"`
			Type  string `json:"type"`
			Phase string `json:"phase"`
		} `json:"item"`
		Turn struct {
			Status string `json:"status"`
		} `json:"turn"`
	} `json:"params"`
}

func (t *codexTurn) run(cwd string, selection AgentSelection, req CompletionRequest) error {
	if err := t.request("initialize", map[string]any{"clientInfo": map[string]any{"name": "gappd", "version": "1"}}, nil); err != nil {
		return err
	}
	if err := t.send(map[string]any{"method": "initialized"}); err != nil {
		return err
	}
	var user codexUserConfig
	if err := t.request("config/read", map[string]any{"includeLayers": false}, &user); err != nil {
		return err
	}
	if user.Config.OpenAIBaseURL != nil {
		return fmt.Errorf("Codex uses a custom endpoint, so notes have no draft")
	}
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := t.request("thread/start", codexThreadParams(cwd, selection.Model, req.System, user), &started); err != nil {
		return err
	}
	params := map[string]any{"threadId": started.Thread.ID, "input": []any{map[string]any{"type": "text", "text": req.User}}}
	if selection.Effort != "" {
		params["effort"] = selection.Effort
	}
	if err := t.sendRequest("turn/start", params); err != nil {
		return err
	}
	return t.readAnswer()
}

// codexUserConfig is the part of the user's Codex config a draft must undo.
type codexUserConfig struct {
	Config struct {
		MCPServers    map[string]json.RawMessage `json:"mcp_servers"`
		OpenAIBaseURL *string                    `json:"openai_base_url"`
	} `json:"config"`
}

func codexThreadParams(cwd, model, system string, user codexUserConfig) map[string]any {
	features := map[string]any{}
	for _, name := range codexDisabledFeatures {
		features[name] = false
	}
	servers := map[string]any{}
	for name := range user.Config.MCPServers {
		servers[name] = map[string]any{"enabled": false}
	}
	params := map[string]any{
		"cwd": cwd, "ephemeral": true, "sandbox": "read-only", "approvalPolicy": "never",
		"modelProvider": "openai", "serviceTier": "default", "baseInstructions": system, "developerInstructions": "",
		"config": map[string]any{
			"features": features, "mcp_servers": servers, "web_search": "disabled", "notify": []string{},
			"project_doc_max_bytes": 0, "include_apps_instructions": false, "include_permissions_instructions": false,
			"include_collaboration_mode_instructions": false, "include_environment_context": false,
			"skills": map[string]any{"include_instructions": false, "bundled": map[string]any{"enabled": false}},
		},
	}
	if model != "" {
		params["model"] = model
	}
	return params
}

// request sends one request and reads up to its reply. Errors name the step
// only, because an app-server message can quote what Gappd sent.
func (t *codexTurn) request(method string, params any, result any) error {
	if err := t.sendRequest(method, params); err != nil {
		return err
	}
	for {
		event, err := t.next()
		if err != nil {
			return fmt.Errorf("Codex draft %s: %w", method, err)
		}
		if event.ID == nil || !codexCatalogIDMatches(*event.ID, t.lastID) {
			continue
		}
		if len(event.Error) > 0 {
			return fmt.Errorf("Codex refused the draft step %s", method)
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(event.Result, result); err != nil {
			return fmt.Errorf("Codex draft %s returned an unreadable reply", method)
		}
		return nil
	}
}

func (t *codexTurn) sendRequest(method string, params any) error {
	t.lastID++
	return t.send(map[string]any{"id": t.lastID, "method": method, "params": params})
}

func (t *codexTurn) send(message map[string]any) error {
	payload, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode Codex draft request: %w", err)
	}
	if _, err := t.stream.in.Write(append(payload, '\n')); err != nil {
		return fmt.Errorf("write Codex draft request: %w", err)
	}
	return nil
}

// next reads one message. A draft answers no requests, so a request from the
// server, such as an approval, ends it.
func (t *codexTurn) next() (codexEvent, error) {
	for {
		line, err := t.stream.readLine()
		if err != nil {
			return codexEvent{}, fmt.Errorf("Codex app server ended: %w", err)
		}
		var event codexEvent
		if json.Unmarshal(line, &event) != nil {
			continue
		}
		if event.ID != nil && event.Method != "" {
			return codexEvent{}, fmt.Errorf("Codex asked for %s, which a draft never allows", event.Method)
		}
		return event, nil
	}
}

func (t *codexTurn) readAnswer() error {
	for {
		event, err := t.next()
		if err != nil {
			return err
		}
		if event.ID != nil && len(event.Error) > 0 {
			return fmt.Errorf("Codex refused the draft step turn/start")
		}
		switch event.Method {
		case "item/started":
			if err := t.startItem(event); err != nil {
				return err
			}
		case "item/agentMessage/delta":
			t.addText(event.Params.ItemID, event.Params.Delta)
		case "turn/completed":
			if event.Params.Turn.Status != "completed" {
				return fmt.Errorf("Codex did not finish the draft (%s)", event.Params.Turn.Status)
			}
			return nil
		}
	}
}

// startItem ends the draft when the model starts anything but text.
func (t *codexTurn) startItem(event codexEvent) error {
	item := event.Params.Item
	switch item.Type {
	case "userMessage", "reasoning":
		return nil
	case "agentMessage":
		if item.Phase == "commentary" {
			if t.commentary == nil {
				t.commentary = map[string]bool{}
			}
			t.commentary[item.ID] = true
		}
		return nil
	default:
		return fmt.Errorf("Codex started %s, which a draft never allows", item.Type)
	}
}

func (t *codexTurn) addText(item, delta string) {
	if delta == "" || t.commentary[item] {
		return
	}
	if item != t.item {
		t.item = item
		t.answer.Reset()
	}
	t.answer.WriteString(delta)
	t.onText(t.answer.String())
}
