package meetingprocessing

import (
	"context"
	"log"

	"github.com/gappd-dev/gappd/internal/ai"
)

// DraftUpdate is the text of one Meeting's draft notes so far, or its end. The first update of a
// draft has no text: it marks the claim, so a reader can tell a newer draft from a replaced one.
// A draft is unchecked and only for the screen; nothing here saves it.
type DraftUpdate struct {
	MeetingID string
	Text      string
	Ended     bool
}

// NotesDrafter writes quick notes that skip the quote and decision checks.
type NotesDrafter interface {
	StreamDraft(context.Context, string, ai.RunOptions, func(string)) error
}

// draftRun is a draft that is written beside the checked notes.
type draftRun struct {
	cancel context.CancelFunc
	// end stops the draft, waits for its agent to exit, and reports the end.
	end func()
}

// startDraft never fails the notes: a draft error only removes the draft.
func (s Service) startDraft(ctx context.Context, meetingID, transcript string, options ai.RunOptions) draftRun {
	drafter, ok := s.notes().(NotesDrafter)
	if s.OnDraft == nil || !ok {
		return draftRun{cancel: func() {}, end: func() {}}
	}
	s.OnDraft(DraftUpdate{MeetingID: meetingID})
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := drafter.StreamDraft(ctx, transcript, options, func(text string) {
			if ctx.Err() == nil {
				s.OnDraft(DraftUpdate{MeetingID: meetingID, Text: text})
			}
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("draft notes failed for meeting %s: %v", meetingID, err)
			s.OnDraft(DraftUpdate{MeetingID: meetingID, Ended: true})
		}
	}()
	return draftRun{cancel: cancel, end: func() {
		cancel()
		<-done
		s.OnDraft(DraftUpdate{MeetingID: meetingID, Ended: true})
	}}
}
