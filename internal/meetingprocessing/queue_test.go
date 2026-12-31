package meetingprocessing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/gappd-dev/gappd/internal/diarize"
	"github.com/gappd-dev/gappd/internal/transcribe"
)

type cancelingTranscriber struct{ cancel context.CancelFunc }

func (c cancelingTranscriber) Transcribe(ctx context.Context, _, _ string) ([]transcribe.Segment, error) {
	c.cancel()
	return nil, ctx.Err()
}

func TestTranscriptionDrainPersistsSourceAndRevision(t *testing.T) {
	store := openTestDB(t)
	defer store.Close()
	meeting := createCapturedMeeting(t, store)
	audioPath := writeUsableAudio(t)
	if _, err := store.Conn.Exec(`UPDATE meetings SET audio_path=? WHERE id=?`, audioPath, meeting.ID); err != nil {
		t.Fatal(err)
	}
	if result, err := (Service{Store: store, Transcriber: fakeTranscriber{}}).Drain(context.Background(), CapabilityTranscription); err != nil || result.Completed != 1 {
		t.Fatalf("Drain() = %#v, %v", result, err)
	}
	segments, err := store.GetSegments(meeting.ID)
	if err != nil || len(segments) != 1 || segments[0].Speaker != db.SpeakerYou || segments[0].SpeakerSource == nil ||
		*segments[0].SpeakerSource != db.SegmentSourceMicrophone || segments[0].SpeakerAssignmentReason == nil ||
		*segments[0].SpeakerAssignmentReason != db.SpeakerAssignmentReasonMicrophone ||
		getMeeting(t, store, meeting.ID).TranscriptRevision != 1 {
		t.Fatalf("segments = %#v, %v", segments, err)
	}
}

func TestDiarizationDrainOutcomes(t *testing.T) {
	for _, mode := range []string{"success", "cancel", "failure"} {
		t.Run(mode, func(t *testing.T) {
			store := openTestDB(t)
			defer store.Close()
			meeting := createCapturedMeeting(t, store)
			if _, err := store.Conn.Exec(`UPDATE meetings SET audio_path=?,transcript='hello',diarization_state=? WHERE id=?`, t.TempDir(), db.DiarizationStatePending, meeting.ID); err != nil {
				t.Fatal(err)
			}
			mic, system := db.SegmentSourceMicrophone, db.SegmentSourceSystem
			_ = store.InsertSegment(&db.Segment{ID: "mic", MeetingID: meeting.ID, Start: 0, End: .5, Text: "mine", Speaker: "You", SpeakerSource: &mic})
			_ = store.InsertSegment(&db.Segment{ID: "system-1", MeetingID: meeting.ID, Start: 0, End: 1, Text: "one", Speaker: "Other", SpeakerSource: &system})
			_ = store.InsertSegment(&db.Segment{ID: "system-2", MeetingID: meeting.ID, Start: 2, End: 3, Text: "two", Speaker: "Other", SpeakerSource: &system})
			windows := []diarize.WindowReport{{DurationSeconds: 3, Clusters: []diarize.LocalCluster{{ID: "a", Centroid: []float64{1}}}, Spans: []diarize.LocalSpan{{ClusterID: "a", StartSeconds: 0, EndSeconds: 1, Quality: 1, Identity: 1}}}}
			runErr := map[string]error{"cancel": context.Canceled, "failure": errors.New("/private/helper: raw stderr")}[mode]
			runner := func(context.Context, string) ([]diarize.WindowReport, error) { return windows, runErr }
			result, err := (Service{Store: store, RunDiarization: runner}).Drain(context.Background(), CapabilityDiarization)
			if err != nil {
				t.Fatal(err)
			}
			got := getMeeting(t, store, meeting.ID)
			segments, _ := store.GetSegments(meeting.ID)
			valid := false
			switch mode {
			case "success":
				valid = result.Completed == 1 && segments[1].Speaker == "Speaker 1" && segments[2].Speaker == "Other" && got.DiarizationJSON != nil && strings.Contains(*got.DiarizationJSON, `"engine":"`+diarize.Engine+`"`) && strings.Contains(*got.DiarizationJSON, `"engineRevision":"`+diarize.EngineRevision+`"`) && strings.Contains(*got.DiarizationJSON, `"semantics":"`+diarize.ProjectionSemantics+`"`) && strings.Contains(*got.DiarizationJSON, `"speakerCount":2`) && strings.Contains(*got.DiarizationJSON, `"coverage":`)
			case "cancel":
				valid = result.Requeued == 1 && got.DiarizationState == db.DiarizationStatePending
			case "failure":
				valid = result.Failed == 1 && got.DiarizationState == db.DiarizationStateDegraded && got.DiarizationError != nil && *got.DiarizationError == "Speaker labeling failed"
			}
			if !valid {
				t.Fatalf("%s: result=%#v meeting=%#v segments=%#v", mode, result, got, segments)
			}
		})
	}
}

func TestCanceledTranscriptionDrainFinalizesClaimForImmediateRequeue(t *testing.T) {
	store := openTestDB(t)
	defer store.Close()
	meeting := createCapturedMeeting(t, store)
	if _, err := store.Conn.Exec(`UPDATE meetings SET audio_path=? WHERE id=?`, *writeUsableAudio(t), meeting.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// The canceled drain may still report the canceled claim check, so only the persisted outcome matters.
	result, _ := (Service{Store: store, Transcriber: cancelingTranscriber{cancel}}).Drain(ctx, CapabilityTranscription)
	if result.Requeued != 1 {
		t.Fatalf("result = %#v", result)
	}
	got := getMeeting(t, store, meeting.ID)
	if got.ProcessingStatus != db.ProcessingStatusPending || got.ProcessingClaimToken != nil {
		t.Fatalf("claim = %q token=%v", got.ProcessingStatus, got.ProcessingClaimToken)
	}
	pending, err := store.PendingStages(context.Background(), time.Now(), claimTTL)
	if err != nil || len(pending) != 1 || pending[0] != db.QueueStageTranscription {
		t.Fatalf("PendingStages() = %#v, %v", pending, err)
	}
}

func TestTransientDrainAttemptsMeetingOnce(t *testing.T) {
	store := openTestDB(t)
	defer store.Close()
	meeting := createCapturedMeeting(t, store)
	if _, err := store.Conn.Exec(`UPDATE meetings SET transcript='hello' WHERE id=?`, meeting.ID); err != nil {
		t.Fatal(err)
	}
	notes := &fakeNotes{err: errors.New("runtime unavailable")}
	service := Service{Store: store, Notes: notes}
	result, err := service.Drain(context.Background(), CapabilitySummarization)
	if err != nil {
		t.Fatal(err)
	}
	if result.Attempted != 1 || result.Requeued != 1 {
		t.Fatalf("result = %#v", result)
	}
	got := getMeeting(t, store, meeting.ID)
	if got.ProcessingStatus != db.ProcessingStatusPending {
		t.Fatalf("status = %q", got.ProcessingStatus)
	}
}

func TestNotesFailureNeverLogsAgentOutput(t *testing.T) {
	store := openTestDB(t)
	defer store.Close()
	meeting := createCapturedMeeting(t, store)
	if _, err := store.Conn.Exec(`UPDATE meetings SET transcript='hello' WHERE id=?`, meeting.ID); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	notes := &fakeNotes{err: fmt.Errorf("extraction failed: %w", &ai.UserActionError{Message: "too slow", Err: errors.New("PRIVATE NOTES")})}
	if _, err := (Service{Store: store, Notes: notes}).Drain(context.Background(), CapabilitySummarization); err != nil {
		t.Fatal(err)
	}
	got := getMeeting(t, store, meeting.ID)
	if got.ProcessingFailureMessage == nil || *got.ProcessingFailureMessage != "too slow" {
		t.Fatalf("failure message = %v", got.ProcessingFailureMessage)
	}
	if !strings.Contains(logged.String(), "too slow") || strings.Contains(logged.String(), "PRIVATE") {
		t.Fatalf("log = %q", logged.String())
	}
}

func TestStoppedDrainNeverFailsAMeeting(t *testing.T) {
	store := openTestDB(t)
	defer store.Close()
	meeting := createCapturedMeeting(t, store)
	if _, err := store.Conn.Exec(`UPDATE meetings SET transcript='hello' WHERE id=?`, meeting.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	claim, err := store.ClaimNext(ctx, db.QueueStageSummarization, time.Now(), time.Minute, db.ClaimFilter{})
	if err != nil || claim == nil {
		t.Fatalf("ClaimNext() = %v, %v", claim, err)
	}
	// The model ran out of time just before the Mac went to sleep.
	notes := &fakeNotes{err: &ai.UserActionError{Message: "too slow", Err: context.DeadlineExceeded}}
	cancel()
	result := DrainResult{}
	if err := (Service{Store: store, Notes: notes}).runClaim(ctx, store, claim, &result); err != nil {
		t.Fatal(err)
	}
	if got := getMeeting(t, store, meeting.ID); got.ProcessingStatus != db.ProcessingStatusPending || result.Requeued != 1 {
		t.Fatalf("status = %q, result = %+v", got.ProcessingStatus, result)
	}
}
