package ai_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/gappd-dev/gappd/internal/meetinglifecycle"
	"github.com/gappd-dev/gappd/internal/meetingprocessing"
)

// slowNotes is a queue with one Meeting and an agent that never answers.
func slowNotes(t *testing.T) (*db.DB, func(context.Context) meetingprocessing.DrainResult, func() *db.Meeting) {
	t.Helper()
	executable := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	provider, err := ai.NewAgentProvider("pi_agent", executable, ai.AgentSelection{})
	if err != nil {
		t.Fatal(err)
	}
	store, err := db.Open(filepath.Join(t.TempDir(), "gappd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.Init(); err != nil {
		t.Fatal(err)
	}
	transcript := "You: hello"
	if err := store.CreateMeeting(&db.Meeting{
		ID: "m", Title: "Slow", StartedAt: "2026-04-10T12:00:00Z", Transcript: &transcript, TranscriptRevision: 1,
		CaptureStatus: db.CaptureStatusCaptured, CaptureStatusUpdatedAt: "2026-04-10T12:30:00Z",
		ProcessingStatus: db.ProcessingStatusPending, ProcessingStatusUpdatedAt: "2026-04-10T12:30:00Z",
		DiarizationState: db.DiarizationStateNotRequested, Tags: "[]", Source: "listen",
	}); err != nil {
		t.Fatal(err)
	}
	service := meetingprocessing.Service{Store: store, Notes: ai.NewPipeline(provider, 0)}
	drain := func(ctx context.Context) meetingprocessing.DrainResult {
		t.Helper()
		result, err := service.Drain(ctx, meetingprocessing.CapabilitySummarization)
		if err != nil && ctx.Err() == nil {
			t.Fatal(err)
		}
		return result
	}
	meeting := func() *db.Meeting {
		t.Helper()
		meeting, err := store.GetMeeting("m")
		if err != nil {
			t.Fatal(err)
		}
		return meeting
	}
	return store, drain, meeting
}

func TestSlowNotesFailOnceAndWaitForTheUser(t *testing.T) {
	ai.SetCompletionTimeout(t, 100*time.Millisecond)
	store, drain, meeting := slowNotes(t)
	if result := drain(context.Background()); result.Failed != 1 || result.Requeued != 0 {
		t.Fatalf("first drain = %+v", result)
	}
	const want = "The model took too long to write these notes. Choose a faster one in Settings, then try again."
	if got := meeting(); got.ProcessingStatus != db.ProcessingStatusFailed || got.ProcessingFailureMessage == nil || *got.ProcessingFailureMessage != want {
		t.Fatalf("failed Meeting = %q, %v", got.ProcessingStatus, got.ProcessingFailureMessage)
	}
	if result := drain(context.Background()); result.Attempted != 0 {
		t.Fatalf("a failed Meeting was tried again: %+v", result)
	}
	module := meetinglifecycle.New(store)
	if result, err := module.RetryNotes(context.Background(), "m", time.Now()); err != nil || !result.Applied ||
		result.Meeting.ProcessingStatus != db.ProcessingStatusPending || result.Meeting.ProcessingFailureMessage != nil {
		t.Fatalf("RetryNotes() = %+v, %v", result, err)
	}
	if result, err := module.RetryNotes(context.Background(), "m", time.Now()); err != nil || result.Applied {
		t.Fatalf("second RetryNotes() = %+v, %v", result, err)
	}
	if result := drain(context.Background()); result.Attempted != 1 || result.Failed != 1 {
		t.Fatalf("drain after retry = %+v", result)
	}
}

// Sleep, quit and a provider switch all stop the drain through its context.
func TestStoppedNotesStayInTheQueue(t *testing.T) {
	ai.SetCompletionTimeout(t, time.Minute)
	_, drain, meeting := slowNotes(t)
	for range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)
		if result := drain(ctx); result.Failed != 0 {
			t.Fatalf("stopped drain = %+v", result)
		}
		if got := meeting(); got.ProcessingStatus != db.ProcessingStatusPending || got.ProcessingFailureMessage != nil {
			t.Fatalf("stopped Meeting = %q, %v", got.ProcessingStatus, got.ProcessingFailureMessage)
		}
	}
}
