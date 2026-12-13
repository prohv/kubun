package consent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeStore struct {
	getFn     func(context.Context, pgtype.UUID, pgtype.UUID) (db.GetConversationAISettingsRow, error)
	updateFn  func(context.Context, pgtype.UUID, pgtype.UUID, bool) (db.UpdateConversationAIEnabledRow, []pgtype.UUID, error)
	consentFn func(context.Context, pgtype.UUID, pgtype.UUID, string, int32) (db.GetConversationAISettingsRow, []pgtype.UUID, error)
}

func (f *fakeStore) GetAISettings(ctx context.Context, convID, userID pgtype.UUID) (db.GetConversationAISettingsRow, error) {
	return f.getFn(ctx, convID, userID)
}
func (f *fakeStore) UpdateAIEnabled(ctx context.Context, convID, userID pgtype.UUID, enabled bool) (db.UpdateConversationAIEnabledRow, []pgtype.UUID, error) {
	return f.updateFn(ctx, convID, userID, enabled)
}
func (f *fakeStore) RecordConsent(ctx context.Context, convID, userID pgtype.UUID, status string, version int32) (db.GetConversationAISettingsRow, []pgtype.UUID, error) {
	return f.consentFn(ctx, convID, userID, status, version)
}

type fakeBroadcaster struct {
	calls int
}

func (b *fakeBroadcaster) BroadcastToUsers(_ []pgtype.UUID, _ any) {
	b.calls++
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

func TestUpdateAISettingsRBACAndE2EE(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	convID := "33333333-3333-3333-3333-333333333333"

	// Forbidden for non-admin group member
	h := NewHandler(&fakeStore{
		updateFn: func(context.Context, pgtype.UUID, pgtype.UUID, bool) (db.UpdateConversationAIEnabledRow, []pgtype.UUID, error) {
			return db.UpdateConversationAIEnabledRow{}, nil, ErrForbidden
		},
	}, nil, zap.NewNop())

	r := chi.NewRouter()
	r.Patch("/conversations/{id}/ai-settings", h.UpdateAISettings)

	req := withAuthUser(httptest.NewRequest(http.MethodPatch, "/conversations/"+convID+"/ai-settings", bytes.NewBufferString(`{"ai_enabled":true}`)), userID)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// 409 Conflict when conversation is E2EE
	hE2EE := NewHandler(&fakeStore{
		updateFn: func(context.Context, pgtype.UUID, pgtype.UUID, bool) (db.UpdateConversationAIEnabledRow, []pgtype.UUID, error) {
			return db.UpdateConversationAIEnabledRow{}, nil, ErrE2EEConflict
		},
	}, nil, zap.NewNop())
	r2 := chi.NewRouter()
	r2.Patch("/conversations/{id}/ai-settings", hE2EE.UpdateAISettings)

	req2 := withAuthUser(httptest.NewRequest(http.MethodPatch, "/conversations/"+convID+"/ai-settings", bytes.NewBufferString(`{"ai_enabled":true}`)), userID)
	rec2 := httptest.NewRecorder()
	r2.ServeHTTP(rec2, req2)
	assert.Equal(t, http.StatusConflict, rec2.Code)
}

func TestRecordConsentBroadcastsUpdate(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	convID := "33333333-3333-3333-3333-333333333333"
	b := &fakeBroadcaster{}

	h := NewHandler(&fakeStore{
		consentFn: func(_ context.Context, cID, _ pgtype.UUID, status string, _ int32) (db.GetConversationAISettingsRow, []pgtype.UUID, error) {
			return db.GetConversationAISettingsRow{
				ConversationID:      cID,
				Type:                "direct",
				AiEnabled:           false,
				EncryptionMode:      "server_managed",
				ViewerRole:          "member",
				ViewerConsentStatus: status,
				ActiveMemberCount:   2,
				GrantedMemberCount:  1,
				RevokedMemberCount:  1,
			}, []pgtype.UUID{mustUUID(userID)}, nil
		},
	}, b, zap.NewNop())

	r := chi.NewRouter()
	r.Post("/conversations/{id}/consent", h.RecordConsent)

	req := withAuthUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID+"/consent", bytes.NewBufferString(`{"status":"revoked"}`)), userID)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 1, b.calls)

	var body struct {
		AISettings aiSettingsResponse `json:"ai_settings"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "revoked", body.AISettings.ViewerConsentStatus)
	assert.False(t, body.AISettings.AIEnabled)
}
