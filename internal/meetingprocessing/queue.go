package meetingprocessing

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gappd-dev/gappd/internal/ai"
	"github.com/gappd-dev/gappd/internal/db"
	"github.com/gappd-dev/gappd/internal/meetinglifecycle"
)

const claimTTL = 5 * time.Minute

func (s Service) Drain(ctx context.Context, capability Capability) (DrainResult, error) {
	result := DrainResult{Capability: capability}
	store, ok := s.Store.(*db.DB)
	if !ok {
		return result, fmt.Errorf("processing drain requires sqlite store")
	}
	stage, err := capabilityStage(capability)
	if err != nil {
		return result, err
	}
	if err := s.drainClaims(ctx, store, stage, &result); err != nil {
		return result, err
	}
	return result, nil
}

func (s Service) drainClaims(ctx context.Context, store *db.DB, stage db.QueueStage, result *DrainResult) error {
	filter := db.ClaimFilter{ReadyBefore: s.ReadyBefore}
	for {
		claim, err := store.ClaimNext(ctx, stage, s.now(), claimTTL, filter)
		if err != nil {
			return err
		}
		if claim == nil {
			return nil
		}
		filter.Excluded = append(filter.Excluded, claim.Meeting.ID)
		result.Attempted++
		if err := s.runClaim(ctx, store, claim, result); err != nil {
			return err
		}
	}
}

func capabilityStage(capability Capability) (db.QueueStage, error) {
	switch capability {
	case CapabilityTranscription:
		return db.QueueStageTranscription, nil
	case CapabilityDiarization:
		return db.QueueStageDiarization, nil
	case CapabilitySummarization:
		return db.QueueStageSummarization, nil
	default:
		return "", fmt.Errorf("invalid processing capability %q", capability)
	}
}

func (s Service) runClaim(ctx context.Context, store *db.DB, claim *db.ProcessingClaim, result *DrainResult) error {
	lifecycle := meetinglifecycle.New(store)
	stopRenewal := s.maintainClaim(ctx, store, claim)
	defer stopRenewal()
	if claim.Stage == db.QueueStageDiarization {
		return s.diarizeClaim(ctx, store, lifecycle, claim, result)
	}
	if err := s.processClaim(ctx, lifecycle, claim); err != nil {
		// A drain stopped for sleep, quit or a provider switch says nothing about the Meeting.
		if ctx.Err() != nil {
			err = &CategorizedError{Category: ErrorTransient, Err: err}
		} else if action := userAction(err); action != nil {
			// Not err: it can quote the agent's output, which can hold Meeting text.
			log.Printf("notes failed for meeting %s: %s", claim.Meeting.ID, action.Message)
		}
		// Failure finalization must outlive a canceled drain, or the Meeting stays claimed until its lease expires.
		return s.finalizeClaimError(context.WithoutCancel(ctx), lifecycle, claim, result, err)
	}
	result.Completed++
	return nil
}

func (s Service) interruptDiarization(ctx context.Context, lifecycle meetinglifecycle.Module, claim *db.ProcessingClaim, result *DrainResult) error {
	finished, err := lifecycle.InterruptDiarization(context.WithoutCancel(ctx), claim.Meeting.ID, claim.Token, s.now())
	if err == nil && finished.Applied {
		result.Requeued++
	}
	return err
}

func (s Service) failDiarization(ctx context.Context, lifecycle meetinglifecycle.Module, claim *db.ProcessingClaim, result *DrainResult, cause error) error {
	log.Printf("speaker labeling failed for meeting %s: %v", claim.Meeting.ID, cause)
	finished, err := lifecycle.DegradeDiarization(context.WithoutCancel(ctx), claim.Meeting.ID, claim.Token, errors.New("Speaker labeling failed"), s.now())
	if err == nil && finished.Applied {
		result.Failed++
	}
	return err
}

func (s Service) finalizeClaimError(ctx context.Context, lifecycle meetinglifecycle.Module, claim *db.ProcessingClaim, result *DrainResult, claimErr error) error {
	finalized, err := lifecycle.TransitionClaim(ctx, claim.Meeting.ID, claim.Token, s.failureTransition(claimErr, nil))
	if err != nil {
		return errors.Join(claimErr, fmt.Errorf("finalize processing claim: %w", err))
	}
	if !finalized.Applied {
		return nil
	}
	if category(claimErr) == ErrorTransient {
		result.Requeued++
	} else {
		result.Failed++
	}
	return nil
}

func (s Service) processClaim(ctx context.Context, lifecycle meetinglifecycle.Module, claim *db.ProcessingClaim) error {
	switch claim.Stage {
	case db.QueueStageTranscription:
		return s.transcribeClaim(ctx, lifecycle, claim)
	case db.QueueStageSummarization:
		return s.summarizeClaim(ctx, lifecycle, claim)
	default:
		return deterministic(fmt.Errorf("inconsistent meeting artifacts"))
	}
}

func (s Service) transcribeClaim(ctx context.Context, lifecycle meetinglifecycle.Module, claim *db.ProcessingClaim) error {
	if claim.Meeting.AudioPath == nil || *claim.Meeting.AudioPath == "" {
		return deterministic(ErrNoAudio)
	}
	segments, err := s.transcribeStreams(ctx, *claim.Meeting.AudioPath, claim.Meeting.Language, claim.Meeting.ID)
	if err != nil {
		return err
	}
	result, err := lifecycle.SaveClaimTranscript(ctx, claim.Meeting.ID, claim.Token, db.FormatTranscript(segments), segments, s.now())
	if err != nil {
		return err
	}
	if !result.Applied {
		return fmt.Errorf("transcription claim expired")
	}
	return nil
}

func (s Service) summarizeClaim(ctx context.Context, lifecycle meetinglifecycle.Module, claim *db.ProcessingClaim) error {
	if claim.Meeting.Transcript == nil || *claim.Meeting.Transcript == "" {
		return deterministic(ErrNoTranscript)
	}
	input, err := s.notesTranscript(claim.Meeting.ID, *claim.Meeting.Transcript)
	if err != nil {
		return err
	}
	options := notesOptions(&claim.Meeting)
	draft := s.startDraft(ctx, claim.Meeting.ID, input, options)
	// The draft ends after the commit, so a view that then reads the Meeting finds the checked notes.
	defer draft.end()
	extraction, summary, err := s.notes().RunWithOptions(ctx, input, options)
	draft.cancel()
	if err != nil {
		return err
	}
	encoded, err := ai.EncodeExtraction(extraction)
	if err != nil {
		return deterministic(err)
	}
	completion := meetinglifecycle.Completion{Title: extraction.Title, Transcript: *claim.Meeting.Transcript,
		Summary: summary, ExtractionJSON: encoded, At: s.now()}
	return commitClaimCompletion(ctx, lifecycle, claim, completion)
}

func commitClaimCompletion(ctx context.Context, lifecycle meetinglifecycle.Module, claim *db.ProcessingClaim, completion meetinglifecycle.Completion) error {
	result, err := lifecycle.TransitionClaim(ctx, claim.Meeting.ID, claim.Token,
		meetinglifecycle.ProcessingCompleted{Completion: completion})
	if err != nil {
		return err
	}
	if !result.Applied {
		return fmt.Errorf("summarization claim expired")
	}
	return nil
}
