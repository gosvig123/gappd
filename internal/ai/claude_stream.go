package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// streamText runs Claude Code with the same isolation as complete, and with
// partial messages on. Claude Code requires --verbose for stream-json output.
func (claudeCodeAgent) streamText(ctx context.Context, c cli, selection AgentSelection, req CompletionRequest, onText func(string)) error {
	cwd, cleanup, err := emptyWorkspace("Claude Code")
	if err != nil {
		return err
	}
	defer cleanup()
	args := append(claudeArgs("stream-json", selection, req.System), "--verbose", "--include-partial-messages")
	return c.streamDraftLines(ctx, cwd, args, req.User, &claudeDraft{}, onText)
}

// claudeDraft reads `claude --output-format stream-json`. A retried reply
// starts a new message, so only the last message counts.
type claudeDraft struct {
	answer strings.Builder
	done   bool
}

func (d *claudeDraft) line(line []byte) (bool, error) {
	var message struct {
		claudeMessage
		Event struct {
			Type  string `json:"type"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
		} `json:"event"`
	}
	if json.Unmarshal(line, &message) != nil {
		return false, nil
	}
	switch {
	case message.Type == "stream_event" && message.Event.Type == "message_start":
		d.answer.Reset()
	case message.Type == "stream_event" && message.Event.Type == "content_block_delta" && message.Event.Delta.Type == "text_delta":
		d.answer.WriteString(message.Event.Delta.Text)
		return message.Event.Delta.Text != "", nil
	case message.Type == "result":
		if message.IsError || message.Subtype != "success" {
			return false, fmt.Errorf("Claude Code did not finish the draft (%s)", message.Subtype)
		}
		d.done = true
	}
	return false, nil
}

func (d *claudeDraft) text() string { return d.answer.String() }

func (d *claudeDraft) finish() error {
	if !d.done {
		return fmt.Errorf("Claude Code draft had no result")
	}
	return nil
}
