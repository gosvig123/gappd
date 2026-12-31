package meetinglifecycle

import (
	"context"
	"fmt"
	"time"

	"github.com/gappd-dev/gappd/internal/db"
)

func processingActive(meeting *db.Meeting) bool {
	return meeting.CaptureStatus == db.CaptureStatusCaptured &&
		(meeting.ProcessingStatus == db.ProcessingStatusProcessing || meeting.ProcessingStatus == db.ProcessingStatusPending)
}

type TranscriptSaved struct {
	At         time.Time
	Transcript string
}

func (TranscriptSaved) name() string { return "transcript_saved" }

func (t TranscriptSaved) apply(meeting *db.Meeting) (bool, error) {
	if !processingActive(meeting) {
		return false, conflict(meeting, t.name())
	}
	if sameText(meeting.Transcript, t.Transcript) {
		return false, nil
	}
	meeting.Transcript = &t.Transcript
	meeting.TranscriptRevision++
	setProcessing(meeting, db.ProcessingStatusProcessing, timestamp(t.At), nil)
	return true, nil
}

type ProcessingRequeued struct{ At time.Time }

func (ProcessingRequeued) name() string { return "processing_requeued" }
func (t ProcessingRequeued) apply(meeting *db.Meeting) (bool, error) {
	if meeting.ProcessingStatus == db.ProcessingStatusPending {
		return false, nil
	}
	if !processingActive(meeting) {
		return false, conflict(meeting, t.name())
	}
	setProcessing(meeting, db.ProcessingStatusPending, timestamp(t.At), nil)
	return true, nil
}

type ProcessingFailed struct {
	At         time.Time
	Cause      error
	Transcript *string
}

func (ProcessingFailed) name() string { return "processing_failed" }

func (t ProcessingFailed) apply(meeting *db.Meeting) (bool, error) {
	if t.Cause == nil {
		return false, fmt.Errorf("%s transition requires cause", t.name())
	}
	message := t.Cause.Error()
	if processingFailureMatches(meeting, message, t.Transcript) {
		return false, nil
	}
	if !processingActive(meeting) {
		return false, conflict(meeting, t.name())
	}
	if t.Transcript != nil && !sameText(meeting.Transcript, *t.Transcript) {
		meeting.Transcript = t.Transcript
		meeting.TranscriptRevision++
	}
	setProcessing(meeting, db.ProcessingStatusFailed, timestamp(t.At), t.Cause)
	return true, nil
}

func processingFailureMatches(meeting *db.Meeting, message string, transcript *string) bool {
	if meeting.ProcessingStatus != db.ProcessingStatusFailed || !sameText(meeting.ProcessingFailureMessage, message) {
		return false
	}
	return transcript == nil || sameText(meeting.Transcript, *transcript)
}

type Completion struct {
	Title          string
	Transcript     string
	Summary        string
	ExtractionJSON string
	At             time.Time
}

type ProcessingCompleted struct{ Completion Completion }

func (ProcessingCompleted) name() string { return "processing_completed" }

func (t ProcessingCompleted) apply(meeting *db.Meeting) (bool, error) {
	completion := t.Completion
	if completionMatches(meeting, completion) {
		return false, nil
	}
	if !processingActive(meeting) {
		return false, conflict(meeting, t.name())
	}
	applyCompletion(meeting, completion)
	return true, nil
}

func applyCompletion(meeting *db.Meeting, completion Completion) {
	if title := cleanGeneratedMeetingTitle(completion.Title); title != "" && meeting.TitleSource != db.TitleSourceCalendar {
		meeting.Title = title
	}
	if !sameText(meeting.Transcript, completion.Transcript) {
		meeting.Transcript = &completion.Transcript
		meeting.TranscriptRevision++
	}
	meeting.Summary = &completion.Summary
	meeting.SummaryTranscriptRevision = meeting.TranscriptRevision
	meeting.ExtractionJSON = &completion.ExtractionJSON
	setProcessing(meeting, db.ProcessingStatusCompleted, timestamp(completion.At), nil)
}

func completionMatches(meeting *db.Meeting, completion Completion) bool {
	copy := *meeting
	applyCompletion(&copy, completion)
	return meeting.ProcessingStatus == db.ProcessingStatusCompleted && sameCompletion(meeting, &copy)
}

func sameCompletion(a, b *db.Meeting) bool {
	return a.Title == b.Title && samePointers(a.Transcript, b.Transcript) && a.TranscriptRevision == b.TranscriptRevision &&
		samePointers(a.Summary, b.Summary) && a.SummaryTranscriptRevision == b.SummaryTranscriptRevision &&
		samePointers(a.ExtractionJSON, b.ExtractionJSON)
}

func samePointers(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// RetryNotes puts a Meeting whose notes failed back in the queue. It does not
// apply to a Meeting without a transcript, which failed before notes.
func (w Module) RetryNotes(ctx context.Context, id string, at time.Time) (Result, error) {
	result, err := w.store.Conn.ExecContext(ctx, `UPDATE meetings SET processing_status=?,processing_status_updated_at=?,
		processing_failure_message=NULL,processing_claim_token=NULL,processing_claim_expires_at=NULL
		WHERE id=? AND capture_status=? AND processing_status=? AND NULLIF(trim(transcript),'') IS NOT NULL`,
		db.ProcessingStatusPending, timestamp(at), id, db.CaptureStatusCaptured, db.ProcessingStatusFailed)
	if err != nil {
		return Result{}, fmt.Errorf("retry notes of meeting %s: %w", id, err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return Result{}, err
	}
	meeting, err := w.store.GetMeeting(id)
	return Result{Meeting: meeting, Applied: rows > 0}, err
}
