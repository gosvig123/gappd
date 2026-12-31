package ai

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

// UserActionError is a provider failure that comes back on every try until the
// user changes something. Message tells the user what to do; Error keeps the cause.
type UserActionError struct {
	Message string
	Err     error
}

func (e *UserActionError) Error() string { return e.Err.Error() }
func (e *UserActionError) Unwrap() error { return e.Err }

const tooSlowMessage = "The model took too long to write these notes. Choose a faster one in Settings, then try again."

var (
	// Codex waits for a lost network until its time is up, so that is not a slow model.
	agentOffline   = regexp.MustCompile(`(?i)waiting for network`)
	agentSignedOut = regexp.MustCompile(`(?im)^(?:ERROR: )?401\b|unauthorized|authentication_error|invalid.api.key|failed to authenticate|not logged in|/login\b`)
	agentNoModel   = regexp.MustCompile(`(?i)model_not_found|not_found_error|issue with the selected model|\bmodel\b.{0,80}(?:is not supported|does not exist|not found)`)
)

// tooSlow marks an error of a call that used all its own time. A caller that
// stopped the call, for sleep or quit, is not a slow model.
func tooSlow(ctx context.Context, err error) error {
	if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return &UserActionError{Message: tooSlowMessage, Err: err}
	}
	return err
}

// agentFailure marks an agent error that a later try cannot fix. output holds
// only the agent's own error lines, never the prompt. Anything it does not
// know, such as no network or a usage limit, stays an error to try again.
func agentFailure(ctx context.Context, name, output string, err error) error {
	switch {
	case ctx.Err() != nil, agentOffline.MatchString(output):
		return err
	case errors.Is(err, context.DeadlineExceeded):
		return tooSlow(ctx, err)
	case agentSignedOut.MatchString(output):
		return &UserActionError{Message: name + " is signed out. Sign in to it again, then try again.", Err: err}
	case agentNoModel.MatchString(output):
		return &UserActionError{Message: name + " does not offer the chosen model. Choose another one in Settings, then try again.", Err: err}
	default:
		return err
	}
}

// outputLines keeps the lines that match.
func outputLines(output []byte, keep func(string) bool) string {
	var kept []string
	for line := range strings.Lines(string(output)) {
		if keep(line) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "")
}
