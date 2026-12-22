package recording

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	diskCheckInterval = 10 * time.Second
	lowDiskBytes      = 1_000_000_000
	fullDiskBytes     = 200_000_000 // Leaves room to finish the audio files and save the Meeting.
	diskWarning       = "disk"
)

// recordingWarnings keeps the current warning of each audio source and of the disk.
type recordingWarnings struct {
	workflow meetingRecordingWorkflow
	session  recordingSession
	mu       sync.Mutex
	messages map[string]string
}

func (w meetingRecordingWorkflow) newWarnings(session recordingSession) *recordingWarnings {
	return &recordingWarnings{workflow: w, session: session, messages: map[string]string{}}
}

// set replaces the warning of one source; an empty message clears it.
func (r *recordingWarnings) set(source, message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.messages[source] == message {
		return
	}
	r.messages[source] = message
	if r.workflow.events == nil && r.workflow.errOut != nil && message != "" {
		fmt.Fprintf(r.workflow.errOut, "warning: %s\n", message)
	}
	var current []string
	for _, source := range []string{diskWarning, "mic", "system"} {
		if r.messages[source] != "" {
			current = append(current, r.messages[source])
		}
	}
	var cause error
	if len(current) > 0 {
		cause = errors.New(strings.Join(current, " "))
	}
	_ = r.session.emit(EventAudioWarning, cause)
}

// watchDisk warns when space is low and calls stop while the audio can still be saved.
func (r *recordingWarnings) watchDisk(dir string, stop func()) func() {
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(diskCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
			}
			var disk syscall.Statfs_t
			if err := syscall.Statfs(dir, &disk); err != nil {
				continue
			}
			switch free := disk.Bavail * uint64(disk.Bsize); {
			case free < fullDiskBytes:
				r.set(diskWarning, "The disk is almost full. Gappd stopped this recording to save it.")
				stop()
				return
			case free < lowDiskBytes:
				r.set(diskWarning, "The disk is low on space. Free some space, or Gappd will stop this recording.")
			default:
				r.set(diskWarning, "")
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
	}
}
