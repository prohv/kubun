package invitations

import (
	"bytes"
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
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type mockInviteStore struct {
	conv        db.GetConversationForMemberRow
	convErr     error
	createdRow  db.CreateInvitationRow
	listRows    []db.ListActiveInvitationsRow
	revokeErr   error
	joinConvID  pgtype.UUID
	joinAlready bool
	joinErr     error
	lastHash    string
}

func (m *mockInviteStore) GetConversationForMember(context.Context, pgtype.UUID, pgtype.UUID) (db.GetConversationForMemberRow, error) {
	return m.conv, m.convErr
}
func (m *mockInviteStore) CreateInvitation(_ context.Context, arg db.CreateInvitationParams) (db.CreateInvitationRow, error) {
	m.lastHash = arg.TokenHash
	return m.createdRow, nil
}
func (m *mockInviteStore) ListActiveInvitations(context.Context, pgtype.UUID) ([]db.ListActiveInvitationsRow, error) {
	return m.listRows, nil
}
func (m *mockInviteStore) RevokeInvitation(context.Context, pgtype.UUID, pgtype.UUID) error {
	return m.revokeErr
}
func (m *mockInviteStore) JoinByTokenHash(_ context.Context, tokenHash string, _ pgtype.UUID) (pgtype.UUID, bool, error) {
	m.lastHash = tokenHash
	return m.joinConvID, m.joinAlready, m.joinErr
}

func withUser(r *http.Request, id pgtype.UUID) *http.Request {
	return r.WithContext(auth.ContextWithUser(r.Context(), auth.SessionUser{
		UserID:   id,
		Username: "alice",
	}))
}

func TestInvitationHandlers(t *testing.T) {
	aliceID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	convID := pgtype.UUID{Bytes: [16]byte{9}, Valid: true}
	invID := pgtype.UUID{Bytes: [16]byte{7}, Valid: true}

	t.Run("member cannot create invitation", func(t *testing.T) {
		h := NewHandler(&mockInviteStore{
			conv: db.GetConversationForMemberRow{ID: convID, Type: "group", MyRole: "member"},
		}, zap.NewNop())
		r := chi.NewRouter()
		r.Post("/conversations/{id}/invitations", h.Create)

		req := withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/invitations", nil), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("admin creates invitation storing only hash and returning raw token once", func(t *testing.T) {
		store := &mockInviteStore{
			conv: db.GetConversationForMemberRow{ID: convID, Type: "group", MyRole: "admin"},
			createdRow: db.CreateInvitationRow{
				ID:             invID,
				ConversationID: convID,
				ExpiresAt:      pgtype.Timestamptz{Time: time.Now().Add(24 * time.Hour), Valid: true},
			},
		}
		h := NewHandler(store, zap.NewNop())
		r := chi.NewRouter()
		r.Post("/conversations/{id}/invitations", h.Create)

		req := withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/invitations", bytes.NewBufferString(`{"expires_in_hours":24,"max_uses":5}`)), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusCreated, rec.Code)

		var resp map[string]map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		rawToken, _ := resp["invitation"]["token"].(string)
		require.NotEmpty(t, rawToken)
		require.Equal(t, auth.HashToken(rawToken), store.lastHash)
		require.NotEqual(t, rawToken, store.lastHash)
	})

	t.Run("expired or exhausted invite returns 410 Gone", func(t *testing.T) {
		h := NewHandler(&mockInviteStore{joinErr: ErrInviteInvalid}, zap.NewNop())
		req := withUser(httptest.NewRequest(http.MethodPost, "/invitations/join", bytes.NewBufferString(`{"token":"valid-length-token-123456"}`)), aliceID)
		rec := httptest.NewRecorder()
		h.Join(rec, req)
		require.Equal(t, http.StatusGone, rec.Code)
	})
}
