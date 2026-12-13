package intelligence

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeStore struct {
	globalFn  func(context.Context, pgtype.UUID, pgtype.UUID, int32) ([]db.ListGlobalIntelligenceRow, error)
	convFn    func(context.Context, pgtype.UUID, pgtype.UUID) (db.GetConversationIntelligenceRow, error)
	refreshFn func(context.Context, pgtype.UUID, pgtype.UUID) (RefreshResult, error)
	usageFn   func(context.Context, pgtype.UUID) (db.GetAIUsageSummaryLast24hRow, error)
}

func (f *fakeStore) ListGlobal(ctx context.Context, userID, catID pgtype.UUID, limit int32) ([]db.ListGlobalIntelligenceRow, error) {
	return f.globalFn(ctx, userID, catID, limit)
}
func (f *fakeStore) GetConversation(ctx context.Context, convID, userID pgtype.UUID) (db.GetConversationIntelligenceRow, error) {
	return f.convFn(ctx, convID, userID)
}
func (f *fakeStore) RequestManualRefresh(ctx context.Context, convID, userID pgtype.UUID) (RefreshResult, error) {
	return f.refreshFn(ctx, convID, userID)
}
func (f *fakeStore) GetUsageSummary(ctx context.Context, userID pgtype.UUID) (db.GetAIUsageSummaryLast24hRow, error) {
	return f.usageFn(ctx, userID)
}

type fakeWaker struct {
	calls int
}

func (w *fakeWaker) Wake() {
	w.calls++
}

func mustUUID(s string) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(s)
	return id
}

func withAuthUser(r *http.Request, userID string) *http.Request {
	return r.WithContext(auth.ContextWithUser(r.Context(), auth.SessionUser{
		UserID:   mustUUID(userID),
		Username: "alice",
	}))
}

func TestRefresh_FreshDoesNotWakeOrBurnQuota(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	convID := "33333333-3333-3333-3333-333333333333"
	snapID := mustUUID("99999999-9999-9999-9999-999999999999")
	waker := &fakeWaker{}

	h := NewHandler(&fakeStore{
		refreshFn: func(context.Context, pgtype.UUID, pgtype.UUID) (RefreshResult, error) {
			return RefreshResult{
				Queued:    false,
				QuotaUsed: 2,
				Snapshot: &db.GetConversationIntelligenceRow{
					ConversationID:      mustUUID(convID),
					ConversationType:    "group",
					ConversationName:    "Core",
					AiEnabled:           true,
					EncryptionMode:      "server_managed",
					LatestSequence:      10,
					SourceSequenceStart: pgtype.Int8{Int64: 1, Valid: true},
					SourceSequenceEnd:   pgtype.Int8{Int64: 10, Valid: true},
					JobStatus:           "idle",
					SnapshotID:          snapID,
					SnapshotVersion:     pgtype.Int4{Int32: 1, Valid: true},
					StructuredPayload:   []byte(`{"summary":"All good"}`),
					GeneratedAt:         pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
				},
			}, nil
		},
	}, waker, zap.NewNop())

	r := chi.NewRouter()
	r.Post("/conversations/{id}/intelligence/refresh", h.Refresh)

	req := withAuthUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID+"/intelligence/refresh", nil), userID)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0, waker.calls)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "fresh", body["status"])
	assert.Equal(t, float64(2), body["quota_used"])
	assert.Equal(t, float64(8), body["quota_remaining"])
}

func TestRefresh_QueuedWakesWorkerAndEnforcesQuota429(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	convID := "33333333-3333-3333-3333-333333333333"
	waker := &fakeWaker{}

	hQueued := NewHandler(&fakeStore{
		refreshFn: func(context.Context, pgtype.UUID, pgtype.UUID) (RefreshResult, error) {
			return RefreshResult{Queued: true, QuotaUsed: 3}, nil
		},
	}, waker, zap.NewNop())

	r := chi.NewRouter()
	r.Post("/conversations/{id}/intelligence/refresh", hQueued.Refresh)

	req := withAuthUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID+"/intelligence/refresh", nil), userID)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, 1, waker.calls)

	// 429 when 10/24h exhausted
	hQuota := NewHandler(&fakeStore{
		refreshFn: func(context.Context, pgtype.UUID, pgtype.UUID) (RefreshResult, error) {
			return RefreshResult{}, ErrQuotaExceeded
		},
	}, waker, zap.NewNop())

	r2 := chi.NewRouter()
	r2.Post("/conversations/{id}/intelligence/refresh", hQuota.Refresh)
	req2 := withAuthUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID+"/intelligence/refresh", nil), userID)
	rec2 := httptest.NewRecorder()
	r2.ServeHTTP(rec2, req2)
	assert.Equal(t, http.StatusTooManyRequests, rec2.Code)
}

func TestGetUsageSummary(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	h := NewHandler(&fakeStore{
		usageFn: func(context.Context, pgtype.UUID) (db.GetAIUsageSummaryLast24hRow, error) {
			return db.GetAIUsageSummaryLast24hRow{
				ManualRefreshUsed: 4,
				TotalTokens24h:    1250,
			}, nil
		},
	}, nil, zap.NewNop())

	req := withAuthUser(httptest.NewRequest(http.MethodGet, "/api/v1/intelligence/usage", nil), userID)
	rec := httptest.NewRecorder()
	h.GetUsage(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, float64(4), body["manual_refresh_used"])
	assert.Equal(t, float64(6), body["manual_refresh_remaining"])
	assert.Equal(t, float64(1250), body["total_tokens_24h"])
}
