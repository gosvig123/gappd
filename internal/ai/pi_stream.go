package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// streamText runs Pi with the same isolation as complete, in its JSON event mode.
func (piAgent) streamText(ctx context.Context, c cli, selection AgentSelection, req CompletionRequest, onText func(string)) error {
	cwd, cleanup, err := emptyWorkspace("Pi")
	if err != nil {
		return err
	}
	defer cleanup()
	args := append(piArgs(selection, req.System), "--mode", "json")
	return c.streamDraftLines(ctx, cwd, args, req.User, &piDraft{}, onText)
}

// piDraft reads `pi --mode json`. Pi retries a failed reply as a new message,
// so only the last message counts.
type piDraft struct {
	answer strings.Builder
	stop   string
}

func (d *piDraft) line(line []byte) (bool, error) {
	var event struct {
		Type    string `json:"type"`
		Message struct {
			Role       string `json:"role"`
			StopReason string `json:"stopReason"`
		} `json:"message"`
		Update struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
		} `json:"assistantMessageEvent"`
	}
	if json.Unmarshal(line, &event) != nil {
		return false, nil
	}
	switch {
	case event.Type == "message_start" && event.Message.Role == "assistant":
		d.answer.Reset()
		d.stop = ""
	case event.Type == "message_update" && event.Update.Type == "text_delta":
		d.answer.WriteString(event.Update.Delta)
		return event.Update.Delta != "", nil
	case event.Type == "message_end" && event.Message.Role == "assistant":
		d.stop = event.Message.StopReason
	}
	return false, nil
}

func (d *piDraft) text() string { return d.answer.String() }

func (d *piDraft) finish() error {
	if d.stop != "stop" {
		return fmt.Errorf("Pi did not finish the draft (stop reason %q)", d.stop)
	}
	return nil
}
