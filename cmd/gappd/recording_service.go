package main

import (
	"fmt"
	"os"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/appprotocol"
	"github.com/gappd-dev/gappd/internal/config"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/gappd-dev/gappd/internal/livetranscript"
	"github.com/gappd-dev/gappd/internal/meetinglifecycle"
	"github.com/gappd-dev/gappd/internal/meetingprocessing"
	"github.com/gappd-dev/gappd/internal/recording"
	"github.com/gappd-dev/gappd/internal/transcribe"
)

func newMeetingProcessingService(store *db.DB, pipeline *ai.Pipeline) meetingprocessing.Service {
	return meetingprocessing.Service{Store: store, Lifecycle: meetinglifecycle.New(store), Pipeline: pipeline}
}

// runRecording records one Meeting for the desktop app and writes recording events to stdout.
func runRecording(req recording.Request) error {
	_, store, err := loadStore()
	if err != nil {
		return err
	}
	defer store.Close()
	service, err := newRecordingWorkflowService(store)
	if err != nil {
		return err
	}
	return service.Run(req)
}

func newRecordingWorkflowService(store *db.DB) (recording.Service, error) {
	lifecycle := meetinglifecycle.New(store)
	liveTranscript := livetranscript.New(store, lifecycle, livetranscript.TranscriberFunc(transcribe.TranscribeFile))
	service := recording.New(lifecycle, liveTranscript)
	service.Out = os.Stdout
	service.ErrOut = os.Stderr
	baseDir, err := config.GappdDir()
	if err != nil {
		return recording.Service{}, fmt.Errorf("resolve gappd dir for session path: %w", err)
	}
	service.BaseDir = baseDir
	service.Store = store
	service.Events = appprotocol.NewRecordingEventEmitter(os.Stdout, true)
	return service, nil
}
