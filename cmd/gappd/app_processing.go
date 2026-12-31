package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/appprotocol"
	"github.com/gappd-dev/gappd/internal/config"
	"github.com/gappd-dev/gappd/internal/meetingprocessing"
	"github.com/spf13/cobra"
)

const processingClaimTTL = 5 * time.Minute

func appProcessingCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "processing", Short: "Durable meeting processing queue"}
	cmd.AddCommand(appProcessingDrainCmd(), appProcessingPendingCmd())
	return cmd
}

func appProcessingPendingCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "pending", Short: "List runnable processing capabilities", RunE: func(cmd *cobra.Command, args []string) error {
		if !asJSON {
			return fmt.Errorf("app processing pending requires --json")
		}
		_, store, err := loadStore()
		if err != nil {
			return err
		}
		defer store.Close()
		stages, err := store.PendingStages(cmdContext(), time.Now(), processingClaimTTL)
		if err != nil {
			return err
		}
		capabilities := make([]meetingprocessing.Capability, len(stages))
		for index, stage := range stages {
			capabilities[index] = meetingprocessing.Capability(stage)
		}
		return writeJSON(appprotocol.ProcessingPendingResponse{Capabilities: capabilities})
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return cmd
}

func appProcessingDrainCmd() *cobra.Command {
	var capability string
	var readyBefore string
	var asJSON, drafts bool
	cmd := &cobra.Command{
		Use: "drain", Short: "Drain one processing capability",
		RunE: func(cmd *cobra.Command, args []string) error {
			if !asJSON {
				return fmt.Errorf("app processing drain requires --json")
			}
			options := drainOptions{capability: meetingprocessing.Capability(capability), drafts: drafts}
			if readyBefore != "" {
				at, err := time.Parse(time.RFC3339Nano, readyBefore)
				if err != nil {
					return fmt.Errorf("--ready-before must be an RFC 3339 time: %w", err)
				}
				options.readyBefore = at
			}
			return runProcessingDrain(options)
		},
	}
	cmd.Flags().StringVar(&capability, "capability", "", "transcription, diarization, or summarization")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	cmd.Flags().BoolVar(&drafts, "drafts", false, "Write draft notes as JSON lines before the result; does nothing unless an installed agent writes the notes")
	cmd.Flags().StringVar(&readyBefore, "ready-before", "", "Skip Meetings whose processing changed after this RFC 3339 time")
	_ = cmd.MarkFlagRequired("capability")
	return cmd
}

type drainOptions struct {
	capability  meetingprocessing.Capability
	readyBefore time.Time
	drafts      bool
}

func runProcessingDrain(options drainOptions) error {
	cfg, store, err := loadStore()
	if err != nil {
		return err
	}
	defer store.Close()
	// Agent notes run outside the app's Local AI lease, so a switch to Local AI must not reach this drain.
	if options.drafts && !config.IsAgentProvider(cfg.AI.Provider) {
		return writeJSON(appprotocol.ProcessingDrainResponse{Capability: options.capability})
	}
	pipeline, err := processingPipeline(cfg, options.capability)
	if err != nil {
		return err
	}
	service := newMeetingProcessingService(store, pipeline)
	service.ReadyBefore = options.readyBefore
	if options.drafts {
		// Without a handler, writing to a closed stdout ends this process, and the Meeting stays claimed.
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
		service.OnDraft = writeNotesDraft(os.Stdout)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, err := service.Drain(ctx, options.capability)
	if err != nil {
		return err
	}
	return writeJSON(appprotocol.ProcessingDrainResponse{
		Capability: result.Capability, Attempted: result.Attempted, Completed: result.Completed,
		Requeued: result.Requeued, Failed: result.Failed,
	})
}

// writeNotesDraft writes one compact line per update. A failed write means the app is gone, and
// the drain still saves the notes, so the error adds nothing.
func writeNotesDraft(w io.Writer) func(meetingprocessing.DraftUpdate) {
	encoder := json.NewEncoder(w)
	return func(update meetingprocessing.DraftUpdate) {
		_ = encoder.Encode(appprotocol.NotesDraftEvent{Draft: appprotocol.NotesDraft{
			MeetingID: update.MeetingID, Text: update.Text, Ended: update.Ended,
		}})
	}
}

func processingPipeline(cfg config.Config, capability meetingprocessing.Capability) (*ai.Pipeline, error) {
	if capability != meetingprocessing.CapabilitySummarization {
		return nil, nil
	}
	provider, err := newAIProvider(cfg.AI)
	if err != nil {
		return nil, err
	}
	if config.IsAgentProvider(cfg.AI.Provider) {
		if err := provider.Available(); err != nil {
			return nil, fmt.Errorf("preflight %s before summarization: %w", ai.AgentName(cfg.AI.Provider), err)
		}
	}
	return ai.NewPipeline(provider, cfg.AI.Temp), nil
}
