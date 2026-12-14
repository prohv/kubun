package messages

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type mockMsgStore struct {
	listRows  []db.ListMessagesBeforeRow
	listErr   error
	sentMsg   db.Message
	sentUsers []pgtype.UUID
	sendErr   error
	editMsg   db.Message
	editUsers []pgtype.UUID
	editErr   error
	delMsg    db.Message
	delUsers  []pgtype.UUID
	delErr    error
	unreadCnt int64
	markErr   error
	unreadRow db.GetConversationUnreadRow
	unreadErr error
}

func (m mockMsgStore) ListMessages(context.Context, pgtype.UUID, pgtype.UUID, int64) ([]db.ListMessagesBeforeRow, error) {
	return m.listRows, m.listErr
}
func (m mockMsgStore) SendMessage(context.Context, pgtype.UUID, pgtype.UUID, SendParams) (db.Message, []pgtype.UUID, error) {
	return m.sentMsg, m.sentUsers, m.sendErr
}
func (m mockMsgStore) EditMessage(context.Context, pgtype.UUID, pgtype.UUID, string) (db.Message, []pgtype.UUID, error) {
	return m.editMsg, m.editUsers, m.editErr
}
func (m mockMsgStore) DeleteMessage(context.Context, pgtype.UUID, pgtype.UUID) (db.Message, []pgtype.UUID, error) {
	return m.delMsg, m.delUsers, m.delErr
}
func (m mockMsgStore) MarkRead(context.Context, pgtype.UUID, pgtype.UUID, pgtype.UUID) (int64, error) {
	return m.unreadCnt, m.markErr
}
func (m mockMsgStore) GetUnread(context.Context, pgtype.UUID, pgtype.UUID) (db.GetConversationUnreadRow, error) {
	return m.unreadRow, m.unreadErr
}

type mockBroadcaster struct {
	calls int
}

func (b *mockBroadcaster) BroadcastToUsers([]pgtype.UUID, any) {
	b.calls++
}

func withUser(r *http.Request, id pgtype.UUID) *http.Request {
	return r.WithContext(auth.ContextWithUser(r.Context(), auth.SessionUser{
		UserID:   id,
		Username: "alice",
	}))
}

func TestMessageHandlers(t *testing.T) {
	aliceID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	bobID := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	convID := pgtype.UUID{Bytes: [16]byte{9}, Valid: true}
	msgID := pgtype.UUID{Bytes: [16]byte{5}, Valid: true}

	t.Run("rejects empty or oversized message body", func(t *testing.T) {
		h := NewHandler(mockMsgStore{}, nil, zap.NewNop())
		r := chi.NewRouter()
		r.Post("/conversations/{id}/messages", h.Send)

		rec1 := httptest.NewRecorder()
		r.ServeHTTP(rec1, withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/messages", bytes.NewBufferString(`{"body":"   "}`)), aliceID))
		require.Equal(t, http.StatusBadRequest, rec1.Code)

		oversized := `{"body":"` + strings.Repeat("a", 4001) + `"}`
		rec2 := httptest.NewRecorder()
		r.ServeHTTP(rec2, withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/messages", bytes.NewBufferString(oversized)), aliceID))
		require.Equal(t, http.StatusBadRequest, rec2.Code)
	})

	t.Run("send persists and broadcasts to active members", func(t *testing.T) {
		bc := &mockBroadcaster{}
		h := NewHandler(mockMsgStore{
			sentMsg: db.Message{
				ID:             msgID,
				ConversationID: convID,
				SenderID:       aliceID,
				SequenceNumber: 1,
				MessageType:    "text",
				Body:           "hello",
				CreatedAt:      pgtype.Timestamptz{Time: time.Now(), Valid: true},
			},
			sentUsers: []pgtype.UUID{aliceID, bobID},
		}, bc, zap.NewNop())

		r := chi.NewRouter()
		r.Post("/conversations/{id}/messages", h.Send)

		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/messages", bytes.NewBufferString(`{"body":"hello"}`)), aliceID))
		require.Equal(t, http.StatusCreated, rec.Code)
		require.Equal(t, 1, bc.calls)
	})

	t.Run("rejects e2ee message without device or epoch, and returns 409 when mode conflicts", func(t *testing.T) {
		h := NewHandler(mockMsgStore{sendErr: ErrE2EERequired}, nil, zap.NewNop())
		r := chi.NewRouter()
		r.Post("/conversations/{id}/messages", h.Send)

		// Missing epoch/device for e2ee payload -> 400
		rec1 := httptest.NewRecorder()
		r.ServeHTTP(rec1, withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/messages", bytes.NewBufferString(`{"body":"cipher","encryption_mode":"e2ee"}`)), aliceID))
		require.Equal(t, http.StatusBadRequest, rec1.Code)

		// Plaintext sent to E2EE conversation -> 409 Conflict
		rec2 := httptest.NewRecorder()
		r.ServeHTTP(rec2, withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/messages", bytes.NewBufferString(`{"body":"plaintext"}`)), aliceID))
		require.Equal(t, http.StatusConflict, rec2.Code)
	})

	t.Run("non-sender gets 403 on edit and delete", func(t *testing.T) {
		h := NewHandler(mockMsgStore{editErr: ErrForbidden, delErr: ErrForbidden}, nil, zap.NewNop())
		r := chi.NewRouter()
		r.Patch("/messages/{id}", h.Edit)
		r.Delete("/messages/{id}", h.Delete)

		rec1 := httptest.NewRecorder()
		r.ServeHTTP(rec1, withUser(httptest.NewRequest(http.MethodPatch, "/messages/"+msgID.String(), bytes.NewBufferString(`{"body":"x"}`)), bobID))
		require.Equal(t, http.StatusForbidden, rec1.Code)

		rec2 := httptest.NewRecorder()
		r.ServeHTTP(rec2, withUser(httptest.NewRequest(http.MethodDelete, "/messages/"+msgID.String(), nil), bobID))
		require.Equal(t, http.StatusForbidden, rec2.Code)
	})

	t.Run("non-member gets 404 on list and mark-read", func(t *testing.T) {
		h := NewHandler(mockMsgStore{listErr: ErrNotFound, markErr: ErrNotFound}, nil, zap.NewNop())
		r := chi.NewRouter()
		r.Get("/conversations/{id}/messages", h.List)
		r.Post("/conversations/{id}/read", h.MarkRead)

		rec1 := httptest.NewRecorder()
		r.ServeHTTP(rec1, withUser(httptest.NewRequest(http.MethodGet, "/conversations/"+convID.String()+"/messages", nil), aliceID))
		require.Equal(t, http.StatusNotFound, rec1.Code)

		rec2 := httptest.NewRecorder()
		r.ServeHTTP(rec2, withUser(httptest.NewRequest(http.MethodPost, "/conversations/"+convID.String()+"/read", nil), aliceID))
		require.Equal(t, http.StatusNotFound, rec2.Code)
	})
}
