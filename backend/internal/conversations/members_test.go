package conversations

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type rbacMockStore struct {
	mockStore
	targetMember db.GetActiveMemberRow
}

func (m rbacMockStore) GetActiveMember(context.Context, pgtype.UUID, pgtype.UUID) (db.GetActiveMemberRow, error) {
	return m.targetMember, nil
}

func TestMemberRBAC(t *testing.T) {
	aliceID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	bobID := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	convID := pgtype.UUID{Bytes: [16]byte{9}, Valid: true}

	t.Run("member cannot add other members", func(t *testing.T) {
		h := NewHandler(mockStore{
			getRow: db.GetConversationForMemberRow{ID: convID, Type: "group", MyRole: "member"},
		}, zap.NewNop())
		r := chi.NewRouter()
		r.Post("/conversations/{id}/members", h.AddMember)

		req := withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/members", bytes.NewBufferString(`{"user_id":"`+bobID.String()+`"}`)), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("admin cannot remove owner or another admin", func(t *testing.T) {
		h := NewHandler(rbacMockStore{
			mockStore:    mockStore{getRow: db.GetConversationForMemberRow{ID: convID, Type: "group", MyRole: "admin"}},
			targetMember: db.GetActiveMemberRow{UserID: bobID, Role: "admin"},
		}, zap.NewNop())
		r := chi.NewRouter()
		r.Delete("/conversations/{id}/members/{userId}", h.RemoveMember)

		req := withUser(httptest.NewRequest(http.MethodDelete, "/conversations/"+convID.String()+"/members/"+bobID.String(), nil), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("non-owner cannot promote members", func(t *testing.T) {
		h := NewHandler(mockStore{
			getRow: db.GetConversationForMemberRow{ID: convID, Type: "group", MyRole: "admin"},
		}, zap.NewNop())
		r := chi.NewRouter()
		r.Patch("/conversations/{id}/members/{userId}", h.UpdateMemberRole)

		req := withUser(httptest.NewRequest(http.MethodPatch, "/conversations/"+convID.String()+"/members/"+bobID.String(), bytes.NewBufferString(`{"role":"admin"}`)), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("sole owner cannot leave while others remain", func(t *testing.T) {
		h := NewHandler(mockStore{
			getRow:    db.GetConversationForMemberRow{ID: convID, Type: "group", MyRole: "owner"},
			removeErr: ErrInvalidAction,
		}, zap.NewNop())
		r := chi.NewRouter()
		r.Post("/conversations/{id}/leave", h.Leave)

		req := withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/leave", nil), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusConflict, rec.Code)
	})
}
