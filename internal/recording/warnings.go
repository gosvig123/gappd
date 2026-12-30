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
	diskStopMessage   = "The disk is almost full. Gappd stopped this recording to save it."
)

// recordingWarnings keeps the current warning of each audio source and of the disk.
type recordingWarnings struct {
	workflow meetingRecordingWorkflow
	session  recordingSession
	mu       sync.Mutex
	messages map[string]string
}

func (w meetingRecordingWorkflow) newWarnings(session recordingSession) *recordingWarnings {
	// A private copy: capture transitions write the shared Meeting, and a failed reload must not lose a warning.
	meeting := *session.meeting
	session.meeting, session.store = &meeting, nil
	return &recordingWarnings{workflow: w, session: session, messages: map[string]string{}}
}

// set replaces the warning of one source; an empty message clears it. The disk stop message is final:
// it drops the other warnings, because their advice to stop no longer applies.
func (r *recordingWarnings) set(source, message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.messages[source] == message || r.messages[diskWarning] == diskStopMessage {
		return
	}
	if message == diskStopMessage {
		clear(r.messages)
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
	if r.messages["system"] != "" { // The capture helper reconnects the microphone itself.
		current = append(current, "Stop this recording, then record again.")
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
			free, err := freeDiskBytes(dir)
			switch {
			case err != nil:
			case free < fullDiskBytes:
				r.set(diskWarning, diskStopMessage)
				stop()
				return
			case free < lowDiskBytes:
				r.set(diskWarning, "Low disk space. Free some, or Gappd will stop this recording.")
			default:
				r.set(diskWarning, "")
			}
			select {
			case <-done:
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
	}
}

func freeDiskBytes(dir string) (uint64, error) {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(dir, &disk); err != nil {
		return 0, err
	}
	return disk.Bavail * uint64(disk.Bsize), nil
}
