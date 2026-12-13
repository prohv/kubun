package intelligence

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

const ManualRefreshLimit24h int64 = 10

var (
	ErrNotFound        = errors.New("conversation not found")
	ErrAIDisabled      = errors.New("AI is disabled or unavailable for this conversation")
	ErrConsentRequired = errors.New("all active members must grant AI consent before refreshing")
	ErrQuotaExceeded   = errors.New("manual refresh quota exceeded (10 per 24 hours)")
)

// RefreshResult captures the outcome of a manual refresh request.
type RefreshResult struct {
	Queued    bool
	QuotaUsed int64
	Snapshot  *db.GetConversationIntelligenceRow
}

// Store defines intelligence read, usage, and atomic manual-refresh persistence.
type Store interface {
	ListGlobal(ctx context.Context, userID pgtype.UUID, categoryID pgtype.UUID, limit int32) ([]db.ListGlobalIntelligenceRow, error)
	GetConversation(ctx context.Context, convID, userID pgtype.UUID) (db.GetConversationIntelligenceRow, error)
	RequestManualRefresh(ctx context.Context, convID, userID pgtype.UUID) (RefreshResult, error)
	GetUsageSummary(ctx context.Context, userID pgtype.UUID) (db.GetAIUsageSummaryLast24hRow, error)
}

// PGStore implements Store backed by PostgreSQL.
type PGStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGStore creates a PostgreSQL-backed intelligence Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool, queries: db.New(pool)}
}

func (s *PGStore) ListGlobal(ctx context.Context, userID pgtype.UUID, categoryID pgtype.UUID, limit int32) ([]db.ListGlobalIntelligenceRow, error) {
	return s.queries.ListGlobalIntelligence(ctx, db.ListGlobalIntelligenceParams{
		UserID:     userID,
		Limit:      limit,
		CategoryID: categoryID,
	})
}

func (s *PGStore) GetConversation(ctx context.Context, convID, userID pgtype.UUID) (db.GetConversationIntelligenceRow, error) {
	row, err := s.queries.GetConversationIntelligence(ctx, db.GetConversationIntelligenceParams{
		ID:     convID,
		UserID: userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrNotFound
	}
	return row, err
}

func (s *PGStore) GetUsageSummary(ctx context.Context, userID pgtype.UUID) (db.GetAIUsageSummaryLast24hRow, error) {
	return s.queries.GetAIUsageSummaryLast24h(ctx, userID)
}

func (s *PGStore) RequestManualRefresh(ctx context.Context, convID, userID pgtype.UUID) (RefreshResult, error) {
	convView, err := s.GetConversation(ctx, convID, userID)
	if err != nil {
		return RefreshResult{}, err
	}
	if !convView.AiEnabled || convView.EncryptionMode == "e2ee" {
		return RefreshResult{}, ErrAIDisabled
	}

	elig, err := s.queries.GetConversationAIEligibility(ctx, convID)
	if err != nil {
		return RefreshResult{}, err
	}
	if elig.ActiveMemberCount == 0 || elig.GrantedMemberCount != elig.ActiveMemberCount {
		return RefreshResult{}, ErrConsentRequired
	}

	// Free if fresh: return cached snapshot without consuming 24h manual refresh quota.
	var seqEnd int64
	if convView.SourceSequenceEnd.Valid {
		seqEnd = convView.SourceSequenceEnd.Int64
	}
	if convView.LatestSequence == 0 || (convView.SnapshotID.Valid && convView.LatestSequence <= seqEnd) {
		used, err := s.queries.CountManualRefreshesLast24h(ctx, userID)
		if err != nil {
			return RefreshResult{}, err
		}
		return RefreshResult{
			Queued:    false,
			QuotaUsed: used,
			Snapshot:  &convView,
		}, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return RefreshResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)
	if err := q.AcquireUserAdvisoryLock(ctx, userID.String()); err != nil {
		return RefreshResult{}, err
	}

	used, err := q.CountManualRefreshesLast24h(ctx, userID)
	if err != nil {
		return RefreshResult{}, err
	}
	if used >= ManualRefreshLimit24h {
		return RefreshResult{}, ErrQuotaExceeded
	}

	usage, err := q.InsertAIUsage(ctx, db.InsertAIUsageParams{
		UserID:         userID,
		ConversationID: convID,
		RequestType:    "manual_refresh",
		TokenUsage:     0,
		Status:         "queued",
	})
	if err != nil {
		return RefreshResult{}, err
	}

	payloadJSON, err := json.Marshal(map[string]string{"usage_id": usage.ID.String()})
	if err != nil {
		return RefreshResult{}, err
	}

	if _, err := q.UpsertPendingProcessingJob(ctx, db.UpsertPendingProcessingJobParams{
		JobType:        "manual_refresh",
		ConversationID: convID,
		IdempotencyKey: "incremental",
		Payload:        payloadJSON,
		AvailableAt:    pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}); err != nil {
		return RefreshResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return RefreshResult{}, err
	}

	return RefreshResult{
		Queued:    true,
		QuotaUsed: used + 1,
	}, nil
}
