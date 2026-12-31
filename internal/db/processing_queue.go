package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type QueueStage string

const (
	QueueStageTranscription QueueStage = "transcription"
	QueueStageDiarization   QueueStage = "diarization"
	QueueStageSummarization QueueStage = "summarization"
	QueueStageNone          QueueStage = "none"
)

type ProcessingClaim struct {
	Meeting   Meeting
	Token     string
	Stage     QueueStage
	ExpiresAt time.Time
}

// ClaimFilter narrows which Meetings a drain may claim.
type ClaimFilter struct {
	// Excluded are Meetings this drain already tried.
	Excluded []string
	// ReadyBefore, when set, leaves out Meetings whose processing changed after it. Notes that run
	// beside the other steps use it, so a Meeting that just became ready waits for speaker
	// recognition, which skips a claimed Meeting.
	ReadyBefore time.Time
}

// ProcessingArtifactsCurrentSQL reports whether the summary and extraction match the current transcript revision.
func ProcessingArtifactsCurrentSQL(transcriptExpr, revisionExpr string) string {
	return processingArtifactPresentSQL(transcriptExpr) + ` AND NOT (` + processingArtifactsStaleSQL(revisionExpr) + `)`
}

func processingArtifactPresentSQL(expression string) string {
	return `NULLIF(trim(` + expression + `),'') IS NOT NULL`
}

func processingArtifactsStaleSQL(revisionExpr string) string {
	return `NULLIF(trim(summary),'') IS NULL OR NULLIF(trim(extraction_json),'') IS NULL OR summary_transcript_revision<>` + revisionExpr
}

func (d *DB) ClaimNext(ctx context.Context, stage QueueStage, now time.Time, ttl time.Duration, filter ClaimFilter) (*ProcessingClaim, error) {
	token, err := newID()
	if err != nil {
		return nil, err
	}
	expires := now.UTC().Add(ttl)
	query, args := claimStatement(stage, token, now.UTC(), expires, filter)
	meeting, err := scanClaimRow(d.Conn.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim processing meeting: %w", err)
	}
	return &ProcessingClaim{Meeting: *meeting, Token: token, Stage: stage, ExpiresAt: expires}, nil
}

func (d *DB) PendingStages(ctx context.Context, now time.Time, ttl time.Duration) ([]QueueStage, error) {
	stages := []QueueStage{QueueStageTranscription, QueueStageDiarization, QueueStageSummarization}
	pending := make([]QueueStage, 0, len(stages))
	for _, stage := range stages {
		query, args := claimableMeetingQuery(stage, now, ttl, ClaimFilter{})
		var exists bool
		if err := d.Conn.QueryRowContext(ctx, `SELECT EXISTS(`+query+`)`, args...).Scan(&exists); err != nil {
			return nil, fmt.Errorf("check pending %s processing: %w", stage, err)
		}
		if exists {
			pending = append(pending, stage)
		}
	}
	return pending, nil
}

func claimStatement(stage QueueStage, token string, now, expires time.Time, filter ClaimFilter) (string, []any) {
	subquery, queryArgs := claimableMeetingQuery(stage, now, expires.Sub(now), filter)
	args := []any{token, stamp(expires), ProcessingStatusProcessing, stamp(now)}
	args = append(args, queryArgs...)
	query := `UPDATE meetings SET processing_claim_token=?, processing_claim_expires_at=?, processing_status=?,
		processing_status_updated_at=?, processing_failure_message=NULL WHERE id=(` + subquery + `) RETURNING ` + meetingColumns
	return query, args
}

// claimableMeetingQuery picks the newest Meeting first, because that is the one a user waits for.
func claimableMeetingQuery(stage QueueStage, now time.Time, ttl time.Duration, filter ClaimFilter) (string, []any) {
	condition, args := stageCondition(stage)
	staleUnclaimedAt := now.Add(-3 * ttl)
	query := `SELECT id FROM meetings WHERE capture_status=? AND (` + condition + `) AND
		(processing_status=? OR (processing_status=? AND ((processing_claim_token IS NULL AND processing_status_updated_at<=?)
		OR (processing_claim_token IS NOT NULL AND (processing_claim_expires_at IS NULL OR processing_claim_expires_at<=?)))))`
	args = append([]any{CaptureStatusCaptured}, args...)
	args = append(args, ProcessingStatusPending, ProcessingStatusProcessing, stamp(staleUnclaimedAt), stamp(now))
	if !filter.ReadyBefore.IsZero() {
		// Some writers save whole seconds. Without the Z, those sort before a fraction of the same second.
		query += ` AND replace(processing_status_updated_at,'Z','.')<=?`
		args = append(args, stamp(filter.ReadyBefore))
	}
	if len(filter.Excluded) > 0 {
		query += ` AND id NOT IN (` + strings.TrimSuffix(strings.Repeat("?,", len(filter.Excluded)), ",") + `)`
		for _, id := range filter.Excluded {
			args = append(args, id)
		}
	}
	return query + ` ORDER BY started_at DESC, created_at DESC LIMIT 1`, args
}

func stageCondition(stage QueueStage) (string, []any) {
	if stage == QueueStageDiarization {
		return `transcript IS NOT NULL AND trim(transcript)<>'' AND diarization_state IN (?,?)`,
			[]any{DiarizationStatePending, DiarizationStateProcessing}
	}
	if stage == QueueStageSummarization {
		condition := processingArtifactPresentSQL("transcript") + ` AND diarization_state IN (?,?,?,?) AND NOT (` +
			ProcessingArtifactsCurrentSQL("transcript", "transcript_revision") + `)`
		return condition, []any{DiarizationStateNotRequested, DiarizationStateNotApplicable, DiarizationStateCompleted, DiarizationStateDegraded}
	}
	return `transcript IS NULL OR trim(transcript)=''`, nil
}

const meetingColumns = `id,title,started_at,ended_at,capture_status,capture_status_updated_at,capture_failure_message,
	processing_status,processing_status_updated_at,processing_failure_message,processing_claim_token,processing_claim_expires_at,
	audio_path,transcript,transcript_revision,summary,summary_transcript_revision,extraction_json,
	diarization_state,diarization_error,diarization_json,language,tags,source,created_at,
 video_state,video_source_type,video_file,video_start_sec,video_end_sec,video_message,video_origin_host_sec,video_end_host_sec,mic_start_host_sec,system_start_host_sec,title_source`

func scanClaimRow(row *sql.Row) (*Meeting, error) {
	meeting, err := scanMeetingRow(row)
	return &meeting, err
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }
