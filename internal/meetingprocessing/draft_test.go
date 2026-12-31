package meetingprocessing

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/db"
)

// draftingNotes holds the checked notes until the draft has sent its text.
type draftingNotes struct {
	fakeNotes
	draftErr  error
	drafted   chan struct{}
	stopped   chan struct{}
	untilStop bool
}

func (n *draftingNotes) StreamDraft(ctx context.Context, _ string, _ ai.RunOptions, onText func(string)) error {
	defer close(n.stopped)
	onText("## Draft")
	close(n.drafted)
	if n.untilStop {
		<-ctx.Done()
		onText("## Too late")
		return ctx.Err()
	}
	return n.draftErr
}

func (n *draftingNotes) RunWithOptions(ctx context.Context, transcript string, options ai.RunOptions) (*ai.Extraction, string, error) {
	<-n.drafted
	if !n.untilStop {
		<-n.stopped
	}
	return n.fakeNotes.RunWithOptions(ctx, transcript, options)
}

func drainWithDraft(t *testing.T, notes *draftingNotes) (*db.Meeting, DrainResult, []DraftUpdate, string) {
	t.Helper()
	notes.drafted, notes.stopped = make(chan struct{}), make(chan struct{})
	store := openTestDB(t)
	t.Cleanup(func() { store.Close() })
	// Each connection to :memory: is its own database, and draft updates come from another goroutine.
	store.Conn.SetMaxOpenConns(1)
	meeting := createCapturedMeeting(t, store)
	if _, err := store.Conn.Exec(`UPDATE meetings SET transcript='hello' WHERE id=?`, meeting.ID); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var updates []DraftUpdate
	summaryAtEnd := ""
	service := Service{Store: store, Notes: notes, OnDraft: func(update DraftUpdate) {
		mu.Lock()
		defer mu.Unlock()
		updates = append(updates, update)
		if saved := getMeeting(t, store, meeting.ID); update.Ended && saved.Summary != nil {
			summaryAtEnd = *saved.Summary
		} else if !update.Ended && saved.Summary != nil {
			t.Errorf("draft was saved: %q", *saved.Summary)
		}
	}}
	result, err := service.Drain(context.Background(), CapabilitySummarization)
	if err != nil {
		t.Fatal(err)
	}
	return getMeeting(t, store, meeting.ID), result, updates, summaryAtEnd
}

func TestCheckedNotesReplaceARunningDraft(t *testing.T) {
	meeting, result, updates, atEnd := drainWithDraft(t, &draftingNotes{fakeNotes: fakeNotes{title: "Checked", summary: "## Checked"}, untilStop: true})
	if result.Completed != 1 || meeting.Summary == nil || *meeting.Summary != "## Checked" {
		t.Fatalf("result = %#v, summary = %v", result, meeting.Summary)
	}
	if len(updates) != 3 || updates[0].Text != "" || updates[0].Ended || updates[1].Text != "## Draft" || !updates[2].Ended || updates[2].Text != "" {
		t.Fatalf("updates = %#v", updates)
	}
	if atEnd != "## Checked" {
		t.Fatalf("the draft ended before the notes were saved: %q", atEnd)
	}
}

func TestFailedDraftIsRemovedAndNotesFinish(t *testing.T) {
	meeting, result, updates, _ := drainWithDraft(t, &draftingNotes{fakeNotes: fakeNotes{summary: "## Checked"}, draftErr: errors.New("agent stopped")})
	if result.Completed != 1 || meeting.Summary == nil || *meeting.Summary != "## Checked" {
		t.Fatalf("result = %#v, summary = %v", result, meeting.Summary)
	}
	if len(updates) < 3 || !updates[2].Ended {
		t.Fatalf("updates = %#v", updates)
	}
}

func TestFailedNotesLeaveNoDraft(t *testing.T) {
	meeting, result, updates, _ := drainWithDraft(t, &draftingNotes{fakeNotes: fakeNotes{err: errors.New("model unavailable")}, untilStop: true})
	if result.Requeued != 1 || meeting.Summary != nil {
		t.Fatalf("result = %#v, summary = %v", result, meeting.Summary)
	}
	if last := updates[len(updates)-1]; !last.Ended {
		t.Fatalf("updates = %#v", updates)
	}
}
