package meetingprocessing

import (
	"context"
	"os"
	"time"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/diarize"
	"github.com/gappd-dev/gappd/internal/transcribe"
)

type Service struct {
	Store          Store
	Lifecycle      Lifecycle
	Pipeline       *ai.Pipeline
	Transcriber    Transcriber
	RunDiarization func(context.Context, string) ([]diarize.WindowReport, error)
	Notes          NotesGenerator
	Clock          func() time.Time
	// OnDraft, when set, turns on draft notes. Calls for one Meeting never overlap.
	OnDraft func(DraftUpdate)
	// ReadyBefore is passed to every claim of a drain; see db.ClaimFilter.
	ReadyBefore time.Time
}

type appleSpeechTranscriber struct{}

func (appleSpeechTranscriber) Transcribe(ctx context.Context, path, language string) ([]transcribe.Segment, error) {
	return transcribe.TranscribeFile(ctx, path, language)
}

func (s Service) notes() NotesGenerator {
	if s.Notes != nil {
		return s.Notes
	}
	return s.Pipeline
}

func (s Service) transcriber() Transcriber {
	if s.Transcriber != nil {
		return s.Transcriber
	}
	return appleSpeechTranscriber{}
}

func (s Service) runDiarization(ctx context.Context, path string) ([]diarize.WindowReport, error) {
	if s.RunDiarization != nil {
		return s.RunDiarization(ctx, path)
	}
	return (diarize.Supervisor{HelperPath: os.Getenv("GAPPD_DIARIZER_BIN"), ModelsDirectory: os.Getenv("GAPPD_DIARIZATION_MODELS")}).Run(ctx, path)
}

func (s Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}
