package worker

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/ai"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeWorkerStore struct {
	claimFn     func(context.Context, int32) (db.ProcessingJob, error)
	nextAvailFn func(context.Context) (time.Time, error)
	loadFn      func(context.Context, pgtype.UUID, int32) (*JobContext, error)
	saveFn      func(context.Context, SaveSuccessParams) error
	skipFn      func(context.Context, db.ProcessingJob, pgtype.UUID) error
	failFn      func(context.Context, db.ProcessingJob, int32, int32, string, pgtype.UUID) (db.ProcessingJob, error)
}

func (f *fakeWorkerStore) ClaimNextJob(ctx context.Context, lockSeconds int32) (db.ProcessingJob, error) {
	return f.claimFn(ctx, lockSeconds)
}
func (f *fakeWorkerStore) GetNextPendingAvailableAt(ctx context.Context) (time.Time, error) {
	if f.nextAvailFn == nil {
		return time.Time{}, pgx.ErrNoRows
	}
	return f.nextAvailFn(ctx)
}
func (f *fakeWorkerStore) LoadJobContext(ctx context.Context, conversationID pgtype.UUID, maxMessages int32) (*JobContext, error) {
	return f.loadFn(ctx, conversationID, maxMessages)
}
func (f *fakeWorkerStore) SaveSuccess(ctx context.Context, params SaveSuccessParams) error {
	return f.saveFn(ctx, params)
}
func (f *fakeWorkerStore) CompleteSkipped(ctx context.Context, job db.ProcessingJob, usageID pgtype.UUID) error {
	return f.skipFn(ctx, job, usageID)
}
func (f *fakeWorkerStore) FailJob(ctx context.Context, job db.ProcessingJob, maxAttempts, backoffSeconds int32, errorCode string, usageID pgtype.UUID) (db.ProcessingJob, error) {
	return f.failFn(ctx, job, maxAttempts, backoffSeconds, errorCode, usageID)
}

type fakeAIProvider struct {
	fn func(context.Context, ai.SummarizeRequest) (*ai.IntelligencePayload, ai.UsageMetrics, error)
}

func (f *fakeAIProvider) Summarize(ctx context.Context, req ai.SummarizeRequest) (*ai.IntelligencePayload, ai.UsageMetrics, error) {
	return f.fn(ctx, req)
}

type fakeBroadcaster struct {
	calls atomic.Int32
}

func (b *fakeBroadcaster) BroadcastToUsers(_ []pgtype.UUID, _ any) {
	b.calls.Add(1)
}

func mustUUID(s string) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(s)
	return id
}

func TestWorker_SkipsWhenConsentRevokedOrAIDisabled(t *testing.T) {
	convID := mustUUID("33333333-3333-3333-3333-333333333333")
	job := db.ProcessingJob{
		ID:             mustUUID("44444444-4444-4444-4444-444444444444"),
		ConversationID: convID,
		JobType:        "incremental_intelligence",
		Attempts:       1,
	}

	var skippedCalled bool
	var aiCalled bool
	store := &fakeWorkerStore{
		loadFn: func(context.Context, pgtype.UUID, int32) (*JobContext, error) {
			return &JobContext{
				ConversationType: "group",
				AIEnabled:        true,
				EncryptionMode:   "server_managed",
				ActiveMembers:    3,
				GrantedMembers:   2, // Not all active members granted consent!
			}, nil
		},
		skipFn: func(context.Context, db.ProcessingJob, pgtype.UUID) error {
			skippedCalled = true
			return nil
		},
	}
	provider := &fakeAIProvider{
		fn: func(context.Context, ai.SummarizeRequest) (*ai.IntelligencePayload, ai.UsageMetrics, error) {
			aiCalled = true
			return nil, ai.UsageMetrics{}, nil
		},
	}

	w := New(store, provider, nil, zap.NewNop())
	w.processJob(context.Background(), job)

	assert.True(t, skippedCalled)
	assert.False(t, aiCalled)
}

func TestWorker_RetryBackoffAndDeadLetter(t *testing.T) {
	convID := mustUUID("33333333-3333-3333-3333-333333333333")
	usageID := mustUUID("55555555-5555-5555-5555-555555555555")
	job := db.ProcessingJob{
		ID:             mustUUID("44444444-4444-4444-4444-444444444444"),
		ConversationID: convID,
		JobType:        "manual_refresh",
		Payload:        []byte(`{"usage_id":"55555555-5555-5555-5555-555555555555"}`),
		Attempts:       2, // 2nd attempt -> backoff should be 2m = 120s
	}

	var capturedBackoff int32
	var capturedCode string
	var capturedUsageID pgtype.UUID
	var saveCalled bool

	store := &fakeWorkerStore{
		loadFn: func(context.Context, pgtype.UUID, int32) (*JobContext, error) {
			return &JobContext{
				ConversationType: "direct",
				AIEnabled:        true,
				EncryptionMode:   "server_managed",
				ActiveMembers:    2,
				GrantedMembers:   2,
				Messages: []db.ListMessagesForAIProcessingRow{
					{SequenceNumber: 5, SenderUsername: pgtype.Text{String: "alice", Valid: true}, MessageType: "text", Body: "hello"},
				},
			}, nil
		},
		failFn: func(_ context.Context, _ db.ProcessingJob, _ int32, backoffSec int32, code string, uID pgtype.UUID) (db.ProcessingJob, error) {
			capturedBackoff = backoffSec
			capturedCode = code
			capturedUsageID = uID
			return db.ProcessingJob{ConversationID: convID, Status: "pending", Attempts: 2}, nil
		},
		saveFn: func(context.Context, SaveSuccessParams) error {
			saveCalled = true
			return nil
		},
	}
	provider := &fakeAIProvider{
		fn: func(context.Context, ai.SummarizeRequest) (*ai.IntelligencePayload, ai.UsageMetrics, error) {
			return nil, ai.UsageMetrics{}, ai.NewProviderError("gemini_rate_limited", true, ai.ErrRateLimited)
		},
	}

	w := New(store, provider, nil, zap.NewNop())
	defer w.stopAllTimers()
	w.processJob(context.Background(), job)

	assert.False(t, saveCalled)
	assert.Equal(t, int32(120), capturedBackoff)
	assert.Equal(t, "gemini_rate_limited", capturedCode)
	assert.Equal(t, usageID, capturedUsageID)
}

func TestWorker_BatchCharLimitSelfEnqueuesAndBroadcasts(t *testing.T) {
	convID := mustUUID("33333333-3333-3333-3333-333333333333")
	memberID := mustUUID("11111111-1111-1111-1111-111111111111")
	job := db.ProcessingJob{
		ID:             mustUUID("44444444-4444-4444-4444-444444444444"),
		ConversationID: convID,
		JobType:        "incremental_intelligence",
		Attempts:       1,
	}

	var saved SaveSuccessParams
	broadcaster := &fakeBroadcaster{}

	store := &fakeWorkerStore{
		loadFn: func(context.Context, pgtype.UUID, int32) (*JobContext, error) {
			return &JobContext{
				ConversationType: "group",
				AIEnabled:        true,
				EncryptionMode:   "server_managed",
				ActiveMembers:    1,
				GrantedMembers:   1,
				ActiveMemberIDs:  []pgtype.UUID{memberID},
				Messages: []db.ListMessagesForAIProcessingRow{
					{SequenceNumber: 1, SenderUsername: pgtype.Text{String: "alice", Valid: true}, MessageType: "text", Body: strings.Repeat("a", 60)},
					{SequenceNumber: 2, SenderUsername: pgtype.Text{String: "bob", Valid: true}, MessageType: "text", Body: strings.Repeat("b", 60)},
				},
			}, nil
		},
		saveFn: func(_ context.Context, p SaveSuccessParams) error {
			saved = p
			return nil
		},
	}
	provider := &fakeAIProvider{
		fn: func(_ context.Context, req ai.SummarizeRequest) (*ai.IntelligencePayload, ai.UsageMetrics, error) {
			require.Len(t, req.Messages, 1)
			return &ai.IntelligencePayload{Summary: "Batch 1 done"}, ai.UsageMetrics{TotalTokens: 99}, nil
		},
	}

	w := New(store, provider, broadcaster, zap.NewNop(), Config{MaxBatchChars: 80, MaxBatchMessages: 500})
	w.processJob(context.Background(), job)

	assert.Equal(t, int64(1), saved.SourceSeqStart)
	assert.Equal(t, int64(1), saved.SourceSeqEnd)
	assert.True(t, saved.HasMore)
	assert.Equal(t, int32(99), saved.TotalTokens)
	assert.Equal(t, int32(1), broadcaster.calls.Load())
}

func TestWorker_ScheduleDebounceAndImmediateWake(t *testing.T) {
	convID := mustUUID("33333333-3333-3333-3333-333333333333")
	w := New(&fakeWorkerStore{}, nil, nil, zap.NewNop())
	defer w.stopAllTimers()

	// Debounce schedules timer without immediate wake
	w.Schedule(convID, 50*time.Millisecond)
	select {
	case <-w.wakeCh:
		t.Fatal("should not wake immediately during debounce")
	default:
	}

	// Pinning to 0 cancels timer and wakes immediately
	w.Schedule(convID, 0)
	select {
	case <-w.wakeCh:
	default:
		t.Fatal("expected immediate wake signal")
	}
}
