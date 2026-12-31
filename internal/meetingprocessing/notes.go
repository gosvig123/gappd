package meetingprocessing

import (
	"errors"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/gappd-dev/gappd/internal/meetinglang"
	"github.com/gappd-dev/gappd/internal/meetinglifecycle"
)

// notesTranscript is the text a notes model gets: speaker labels, never People names. A
// transcript saved without segments has no assigned People, so it is sent as saved.
func (s Service) notesTranscript(meetingID, saved string) (string, error) {
	segments, err := s.Store.GetSegments(meetingID)
	if err != nil {
		return "", err
	}
	if len(segments) == 0 {
		return saved, nil
	}
	return db.FormatLabeledTranscript(segments), nil
}

func notesOptions(meeting *db.Meeting) ai.RunOptions {
	return ai.RunOptions{Language: meetinglang.Normalize(meeting.Language)}
}

func (s Service) failureTransition(err error, transcript *string) meetinglifecycle.Transition {
	if category(err) == ErrorTransient {
		return meetinglifecycle.ProcessingRequeued{At: s.now()}
	}
	if action := userAction(err); action != nil {
		err = errors.New(action.Message)
	}
	return meetinglifecycle.ProcessingFailed{At: s.now(), Cause: err, Transcript: transcript}
}
