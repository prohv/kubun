package worker

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/ai"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

// JobContext holds everything needed to evaluate eligibility and run AI for one conversation.
type JobContext struct {
	ConversationType string
	AIEnabled        bool
	EncryptionMode   string
	ActiveMembers    int64
	GrantedMembers   int64
	LastProcessedSeq int64
	PreviousSnapshot *ai.IntelligencePayload
	Messages         []db.ListMessagesForAIProcessingRow
	ActiveMemberIDs  []pgtype.UUID
}

// SaveSuccessParams captures the outputs persisted atomically after Gemini succeeds.
type SaveSuccessParams struct {
	Job            db.ProcessingJob
	Payload        *ai.IntelligencePayload
	SourceSeqStart int64
	SourceSeqEnd   int64
	TotalTokens    int32
	HasMore        bool
	UsageID        pgtype.UUID
}

// Store defines the persistence operations required by Worker.
type Store interface {
	ClaimNextJob(ctx context.Context, lockSeconds int32) (db.ProcessingJob, error)
	GetNextPendingAvailableAt(ctx context.Context) (time.Time, error)
	LoadJobContext(ctx context.Context, conversationID pgtype.UUID, maxMessages int32) (*JobContext, error)
	SaveSuccess(ctx context.Context, params SaveSuccessParams) error
	CompleteSkipped(ctx context.Context, job db.ProcessingJob, usageID pgtype.UUID) error
	FailJob(ctx context.Context, job db.ProcessingJob, maxAttempts, backoffSeconds int32, errorCode string, usageID pgtype.UUID) (db.ProcessingJob, error)
}

// PGStore implements Store backed by PostgreSQL.
type PGStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGStore constructs a PostgreSQL-backed worker Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool, queries: db.New(pool)}
}

func (s *PGStore) ClaimNextJob(ctx context.Context, lockSeconds int32) (db.ProcessingJob, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.ProcessingJob{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	job, err := s.queries.WithTx(tx).ClaimNextProcessingJob(ctx, lockSeconds)
	if err != nil {
		return db.ProcessingJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.ProcessingJob{}, err
	}
	return job, nil
}

func (s *PGStore) GetNextPendingAvailableAt(ctx context.Context) (time.Time, error) {
	ts, err := s.queries.GetNextPendingAvailableAt(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return ts.Time, nil
}

func (s *PGStore) LoadJobContext(ctx context.Context, conversationID pgtype.UUID, maxMessages int32) (*JobContext, error) {
	elig, err := s.queries.GetConversationAIEligibility(ctx, conversationID)
	if err != nil {
		return nil, err
	}

	jctx := &JobContext{
		ConversationType: elig.Type,
		AIEnabled:        elig.AiEnabled,
		EncryptionMode:   elig.EncryptionMode,
		ActiveMembers:    elig.ActiveMemberCount,
		GrantedMembers:   elig.GrantedMemberCount,
	}

	if !elig.AiEnabled || elig.EncryptionMode == "e2ee" || elig.ActiveMemberCount == 0 || elig.GrantedMemberCount != elig.ActiveMemberCount {
		return jctx, nil
	}

	state, err := s.queries.GetAIProcessingState(ctx, conversationID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		jctx.LastProcessedSeq = state.LastProcessedSequence
	}

	snap, err := s.queries.GetIntelligenceSnapshot(ctx, conversationID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil && len(snap.StructuredPayload) > 0 {
		var prev ai.IntelligencePayload
		if json.Unmarshal(snap.StructuredPayload, &prev) == nil {
			jctx.PreviousSnapshot = &prev
		}
	}

	msgs, err := s.queries.ListMessagesForAIProcessing(ctx, db.ListMessagesForAIProcessingParams{
		ConversationID: conversationID,
		SequenceNumber: jctx.LastProcessedSeq,
		Limit:          maxMessages,
	})
	if err != nil {
		return nil, err
	}
	jctx.Messages = msgs

	memberIDs, err := s.queries.ListActiveMemberIDs(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	jctx.ActiveMemberIDs = memberIDs
	return jctx, nil
}

func (s *PGStore) SaveSuccess(ctx context.Context, params SaveSuccessParams) error {
	payloadBytes, err := json.Marshal(params.Payload)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)

	if _, err := q.UpsertIntelligenceSnapshot(ctx, db.UpsertIntelligenceSnapshotParams{
		ConversationID:      params.Job.ConversationID,
		StructuredPayload:   payloadBytes,
		Version:             1,
		SourceSequenceStart: params.SourceSeqStart,
		SourceSequenceEnd:   params.SourceSeqEnd,
	}); err != nil {
		return err
	}

	if _, err := q.AdvanceAIProcessingCursor(ctx, db.AdvanceAIProcessingCursorParams{
		ConversationID:        params.Job.ConversationID,
		LastProcessedSequence: params.SourceSeqEnd,
	}); err != nil {
		return err
	}

	if params.UsageID.Valid {
		if _, err := tx.Exec(ctx, `
			UPDATE ai_usage
			SET token_usage = $2, status = 'succeeded'
			WHERE id = $1
		`, params.UsageID, params.TotalTokens); err != nil {
			return err
		}
	} else {
		if _, err := q.InsertAIUsage(ctx, db.InsertAIUsageParams{
			UserID:         pgtype.UUID{},
			ConversationID: params.Job.ConversationID,
			RequestType:    "background_incremental",
			TokenUsage:     params.TotalTokens,
			Status:         "succeeded",
		}); err != nil {
			return err
		}
	}

	if err := q.CompleteProcessingJob(ctx, params.Job.ID); err != nil {
		return err
	}

	if params.HasMore {
		if _, err := q.UpsertPendingProcessingJob(ctx, db.UpsertPendingProcessingJobParams{
			JobType:        "incremental_intelligence",
			ConversationID: params.Job.ConversationID,
			IdempotencyKey: "incremental",
			Payload:        []byte("{}"),
			AvailableAt:    pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
		}); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

func (s *PGStore) CompleteSkipped(ctx context.Context, job db.ProcessingJob, usageID pgtype.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)
	if usageID.Valid {
		if _, err := tx.Exec(ctx, `UPDATE ai_usage SET status = 'skipped' WHERE id = $1`, usageID); err != nil {
			return err
		}
	}
	if err := q.CompleteProcessingJob(ctx, job.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) FailJob(ctx context.Context, job db.ProcessingJob, maxAttempts, backoffSeconds int32, errorCode string, usageID pgtype.UUID) (db.ProcessingJob, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.ProcessingJob{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)
	updated, err := q.FailProcessingJob(ctx, db.FailProcessingJobParams{
		ID:             job.ID,
		MaxAttempts:    maxAttempts,
		BackoffSeconds: backoffSeconds,
		ErrorCode:      errorCode,
	})
	if err != nil {
		return db.ProcessingJob{}, err
	}

	if updated.Status == "dead_letter" && usageID.Valid {
		if _, err := tx.Exec(ctx, `UPDATE ai_usage SET status = 'failed' WHERE id = $1`, usageID); err != nil {
			return db.ProcessingJob{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return db.ProcessingJob{}, err
	}
	return updated, nil
}
