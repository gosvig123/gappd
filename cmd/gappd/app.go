package main

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/gappd-dev/gappd/internal/appprotocol"
	"github.com/gappd-dev/gappd/internal/capture"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/gappd-dev/gappd/internal/meetinglang"
	"github.com/gappd-dev/gappd/internal/meetinglifecycle"
	"github.com/gappd-dev/gappd/internal/meetingprocessing"
	"github.com/gappd-dev/gappd/internal/recording"
	"github.com/spf13/cobra"
)

const (
	notesRetryUnavailableMessage           = "notes retry is available only for a meeting whose notes failed"
	speakerLabelingRetryUnavailableMessage = "speaker labeling retry is not available for this meeting"
	speakerLabelingRetryBusyMessage        = "speaker labeling retry is available after meeting processing finishes"
)

func appCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "app",
		Short: "Machine-readable commands for the desktop app",
	}
	cmd.AddCommand(appConfigCmd(), appDevicesCmd(), appMeetingsCmd(), appProcessingCmd(), appRecordCmd())
	return cmd
}

func appDevicesCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List available audio input devices as JSON",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !asJSON {
				return fmt.Errorf("app devices requires --json")
			}
			devices, err := capture.ListAudioDevices()
			if err != nil {
				return err
			}
			out := make([]appprotocol.Device, 0, len(devices))
			for _, device := range devices {
				out = append(out, appprotocol.Device(device))
			}
			return writeJSON(appprotocol.DevicesResponse{Devices: out})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return cmd
}

func appMeetingsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "meetings", Short: "Machine-readable meeting access"}
	cmd.AddCommand(appAgendaCmd(), appVoiceTargetsCmd(), appRecognizeSpeakersCmd(), appMeetingTimesCmd(), appPeopleCmd(), appUpdatePersonCmd(), appMergePeopleCmd(), appPersonActionItemsCmd(), appMeetingActionItemsCmd(), appPersonFactsCmd(), appExtractPersonFactsCmd(), appHidePersonFactCmd(), appQueuePersonFactsCmd(), appPersonSummaryCmd(), appImportPeopleCmd(), appAssignSpeakerCmd(), appSpeakerClipCmd(), appVideoAssetCmd(), appCompactStorageCmd(), appMeetingsListCmd(), appMeetingsSearchCmd(), appMeetingsShowCmd(), appMeetingsRetryDiarizationCmd(), appMeetingsRetryNotesCmd(), appMeetingsSetCalendarTitleCmd(), appMeetingsDeleteCmd(), appMeetingsSetLanguageCmd())
	return cmd
}

func appRecordCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "record",
		Short: "Machine-readable recording entrypoints",
	}
	cmd.AddCommand(appRecordStartCmd(), appRecordRecoverStaleCmd())
	return cmd
}

func appRecordStartCmd() *cobra.Command {
	var deviceUID string
	var title string
	var titleSource string
	var mode string
	var language string
	var speakerLabelsEnabled bool
	var screenVideoEnabled bool

	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start a recording for the desktop app",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRecording(recording.Request{DeviceUID: deviceUID, Title: title, TitleSource: titleSource, Mode: capture.CaptureMode(mode), Language: language, SpeakerLabelsEnabled: &speakerLabelsEnabled, ScreenVideoEnabled: screenVideoEnabled})
		},
	}
	cmd.Flags().StringVar(&deviceUID, "device", "", "Audio device UID (default: the macOS input device)")
	cmd.Flags().StringVar(&title, "title", "", "Session title")
	cmd.Flags().StringVar(&titleSource, "title-source", "", "Where the title came from: calendar keeps it when notes are ready")
	cmd.Flags().StringVar(&mode, "mode", string(capture.ModeBoth), "Capture mode: mic, system, or both")
	cmd.Flags().StringVar(&language, "language", meetinglang.DefaultCode, "Apple Speech locale for transcript and summary")
	cmd.Flags().BoolVar(&speakerLabelsEnabled, "speaker-labels-enabled", true, "Run speaker labeling before summary")
	cmd.Flags().BoolVar(&screenVideoEnabled, "screen-video-enabled", false, "Ask for Screen video source for this Meeting")
	cmd.SilenceUsage, cmd.SilenceErrors = true, true // The desktop app shows stderr to the user.
	return cmd
}

func appRecordRecoverStaleCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "recover-stale",
		Short: "Recover stale desktop recordings",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAppRecoverStale(asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return cmd
}

func runAppRecoverStale(asJSON bool) error {
	if !asJSON {
		return fmt.Errorf("app record recover-stale requires --json")
	}
	_, store, err := loadStore()
	if err != nil {
		return err
	}
	defer store.Close()
	recovered, err := recoverStaleRecordings(store)
	if err != nil {
		return err
	}
	return writeJSON(appprotocol.RecoverStaleRecordingsResponse{Recovered: recovered})
}

func recoverStaleRecordings(store *db.DB) (int, error) {
	recovery := meetingprocessing.Recovery{Store: store, Lifecycle: meetinglifecycle.New(store)}
	return recovery.RecoverStale(cmdContext(), meetingprocessing.RecoveryOptions{})
}

func appMeetingsListCmd() *cobra.Command {
	return meetingJSONCommand("list", nil, func(_ []string) error {
		_, store, err := loadStore()
		if err != nil {
			return err
		}
		defer store.Close()
		entries, err := store.ListMeetingEntries(-1) // Complete history also feeds consented cloud sync.
		if err != nil {
			return err
		}
		speakers, err := store.ListMeetingSpeakers()
		if err != nil {
			return err
		}
		return writeJSON(appprotocol.MeetingsResponse{Meetings: appprotocol.BuildMeetingListViews(entries, speakers)})
	})
}

func appMeetingsSearchCmd() *cobra.Command {
	var query string
	cmd := meetingJSONCommand("search", nil, func(_ []string) error {
		_, store, err := loadStore()
		if err != nil {
			return err
		}
		defer store.Close()
		ids, err := store.SearchMeetingIDs(query)
		if err != nil {
			return err
		}
		return writeJSON(appprotocol.MeetingSearchResponse{IDs: ids})
	})
	cmd.Flags().StringVar(&query, "query", "", "Search query across title, transcript, and summary")
	return cmd
}

func appMeetingsShowCmd() *cobra.Command {
	return meetingJSONCommand("show [meeting-id]", cobra.ExactArgs(1), func(args []string) error {
		_, store, err := loadStore()
		if err != nil {
			return err
		}
		defer store.Close()
		return writeAppMeeting(store, args[0])
	})
}

func appMeetingsSetCalendarTitleCmd() *cobra.Command {
	var title, fallback string
	cmd := meetingJSONCommand("set-calendar-title [meeting-id]", cobra.ExactArgs(1), func(args []string) error {
		_, store, err := loadStore()
		if err != nil {
			return err
		}
		defer store.Close()
		if _, err := meetinglifecycle.New(store).SetCalendarTitle(cmdContext(), args[0], title, fallback); err != nil {
			return err
		}
		return writeAppMeeting(store, args[0])
	})
	cmd.Flags().StringVar(&title, "title", "", "Calendar event title; empty unlinks the event")
	cmd.Flags().StringVar(&fallback, "fallback", "", "Title after unlinking when the Meeting has no AI title")
	return cmd
}

func appMeetingsRetryNotesCmd() *cobra.Command {
	return meetingJSONCommand("retry-notes [meeting-id]", cobra.ExactArgs(1), func(args []string) error {
		_, store, err := loadStore()
		if err != nil {
			return err
		}
		defer store.Close()
		result, err := meetinglifecycle.New(store).RetryNotes(cmdContext(), args[0], time.Now())
		if errors.Is(err, sql.ErrNoRows) || err == nil && !result.Applied {
			return errors.New(notesRetryUnavailableMessage)
		}
		if err != nil {
			return err
		}
		return writeAppMeeting(store, args[0])
	})
}

func appMeetingsRetryDiarizationCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "retry-diarization [meeting-id]", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		cmd.Root().SilenceUsage = true
		if !asJSON {
			return fmt.Errorf("app meetings retry-diarization requires --json")
		}
		_, store, err := loadStore()
		if err != nil {
			return err
		}
		defer store.Close()
		result, err := meetinglifecycle.New(store).RetryDiarization(cmdContext(), args[0], time.Now())
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New(speakerLabelingRetryUnavailableMessage)
		}
		if err != nil {
			return err
		}
		if !result.Applied {
			if result.Meeting != nil && result.Meeting.DiarizationState == db.DiarizationStateDegraded && result.Meeting.ProcessingStatus == db.ProcessingStatusProcessing {
				return errors.New(speakerLabelingRetryBusyMessage)
			}
			return errors.New(speakerLabelingRetryUnavailableMessage)
		}
		return writeAppMeeting(store, args[0])
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return cmd
}

func appMeetingDetailFor(store *db.DB, id string) (appprotocol.MeetingDetail, error) {
	meeting, segments, err := loadMeetingDetail(store, id)
	if err != nil {
		return appprotocol.MeetingDetail{}, err
	}
	suggestions, err := store.SpeakerSuggestions(id)
	if err != nil {
		return appprotocol.MeetingDetail{}, fmt.Errorf("load speaker suggestions for Meeting %s: %w", id, err)
	}
	return appprotocol.WithSpeakerSuggestions(appprotocol.BuildAppMeetingDetail(*meeting, segments), suggestions), nil
}

func loadMeetingDetail(store *db.DB, id string) (*db.Meeting, []db.Segment, error) {
	meeting, err := store.GetMeeting(id)
	if err != nil {
		return nil, nil, fmt.Errorf("meeting not found: %w", err)
	}
	segments, err := store.GetSegments(id)
	return meeting, segments, err
}
