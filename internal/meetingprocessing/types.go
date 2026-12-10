package meetingprocessing

import (
	"context"
	"errors"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/gappd-dev/gappd/internal/meetinglifecycle"
	"github.com/gappd-dev/gappd/internal/transcribe"
)

var (
	ErrNoAudio      = errors.New("no audio captured")
	ErrNoTranscript = errors.New("no transcript found")
)

type Store interface {
	GetMeeting(string) (*db.Meeting, error)
	GetSegments(string) ([]db.Segment, error)
}

type Lifecycle interface {
	Transition(context.Context, string, meetinglifecycle.Transition) (meetinglifecycle.Result, error)
}

type Transcriber interface {
	Transcribe(context.Context, string, string) ([]transcribe.Segment, error)
}

type NotesGenerator interface {
	RunWithOptions(context.Context, string, ai.RunOptions) (*ai.Extraction, string, error)
}
