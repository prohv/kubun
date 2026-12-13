package conversations

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type mockStore struct {
	listRows   []db.ListUserConversationsRow
	getRow     db.GetConversationForMemberRow
	getErr     error
	directConv db.Conversation
	groupConv  db.Conversation
	updateConv db.Conversation
	members    []db.ListConversationMembersRow
	addErr     error
	roleErr    error
	removeErr  error
}

func (m mockStore) ListUserConversations(context.Context, pgtype.UUID) ([]db.ListUserConversationsRow, error) {
	return m.listRows, nil
}
func (m mockStore) GetConversationForMember(context.Context, pgtype.UUID, pgtype.UUID) (db.GetConversationForMemberRow, error) {
	return m.getRow, m.getErr
}
func (m mockStore) CreateDirectConversation(context.Context, pgtype.UUID, pgtype.UUID) (db.Conversation, error) {
	return m.directConv, nil
}
func (m mockStore) CreateGroupConversation(context.Context, pgtype.UUID, string, string, []pgtype.UUID) (db.Conversation, error) {
	return m.groupConv, nil
}
func (m mockStore) UpdateConversation(context.Context, pgtype.UUID, string, string) (db.Conversation, error) {
	return m.updateConv, nil
}
func (m mockStore) GetActiveMember(context.Context, pgtype.UUID, pgtype.UUID) (db.GetActiveMemberRow, error) {
	return db.GetActiveMemberRow{}, nil
}
func (m mockStore) ListConversationMembers(context.Context, pgtype.UUID) ([]db.ListConversationMembersRow, error) {
	return m.members, nil
}
func (m mockStore) AddGroupMember(context.Context, pgtype.UUID, pgtype.UUID) error {
	return m.addErr
}
func (m mockStore) UpdateMemberRole(context.Context, pgtype.UUID, pgtype.UUID, string) error {
	return m.roleErr
}
func (m mockStore) RemoveMember(context.Context, pgtype.UUID, pgtype.UUID, bool) error {
	return m.removeErr
}

func withUser(r *http.Request, id pgtype.UUID) *http.Request {
	return r.WithContext(auth.ContextWithUser(r.Context(), auth.SessionUser{
		UserID:   id,
		Username: "alice",
	}))
}

func TestConversationHandlers(t *testing.T) {
	aliceID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	bobID := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	convID := pgtype.UUID{Bytes: [16]byte{9}, Valid: true}

	t.Run("cannot start DM with self", func(t *testing.T) {
		h := NewHandler(mockStore{}, zap.NewNop())
		body := `{"type":"direct","peer_id":"` + aliceID.String() + `"}`
		req := withUser(httptest.NewRequest(http.MethodPost, "/conversations", bytes.NewBufferString(body)), aliceID)
		rec := httptest.NewRecorder()
		h.Create(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("creates DM with ai_enabled=false and group with ai_enabled=true", func(t *testing.T) {
		h := NewHandler(mockStore{
			directConv: db.Conversation{ID: convID, Type: "direct", AiEnabled: false, EncryptionMode: "server_managed"},
			groupConv:  db.Conversation{ID: convID, Type: "group", Name: "Study", AiEnabled: true, EncryptionMode: "server_managed"},
		}, zap.NewNop())

		dmBody := `{"type":"direct","peer_id":"` + bobID.String() + `"}`
		dmRec := httptest.NewRecorder()
		h.Create(dmRec, withUser(httptest.NewRequest(http.MethodPost, "/conversations", bytes.NewBufferString(dmBody)), aliceID))
		require.Equal(t, http.StatusCreated, dmRec.Code)

		var dmResp map[string]map[string]any
		require.NoError(t, json.Unmarshal(dmRec.Body.Bytes(), &dmResp))
		require.Equal(t, false, dmResp["conversation"]["ai_enabled"])

		grpBody := `{"type":"group","name":"Study","member_ids":["` + bobID.String() + `"]}`
		grpRec := httptest.NewRecorder()
		h.Create(grpRec, withUser(httptest.NewRequest(http.MethodPost, "/conversations", bytes.NewBufferString(grpBody)), aliceID))
		require.Equal(t, http.StatusCreated, grpRec.Code)

		var grpResp map[string]map[string]any
		require.NoError(t, json.Unmarshal(grpRec.Body.Bytes(), &grpResp))
		require.Equal(t, true, grpResp["conversation"]["ai_enabled"])
	})

	t.Run("non-member gets 404 on Get (IDOR guard)", func(t *testing.T) {
		h := NewHandler(mockStore{getErr: pgx.ErrNoRows}, zap.NewNop())
		r := chi.NewRouter()
		r.Get("/conversations/{id}", h.Get)

		req := withUser(httptest.NewRequest(http.MethodGet, "/conversations/"+convID.String(), nil), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("regular member gets 403 when updating group name", func(t *testing.T) {
		h := NewHandler(mockStore{
			getRow: db.GetConversationForMemberRow{ID: convID, Type: "group", MyRole: "member"},
		}, zap.NewNop())
		r := chi.NewRouter()
		r.Patch("/conversations/{id}", h.Update)

		req := withUser(httptest.NewRequest(http.MethodPatch, "/conversations/"+convID.String(), bytes.NewBufferString(`{"name":"Hacked"}`)), aliceID)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	})
}
