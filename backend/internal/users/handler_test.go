package users

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type mockUserStore struct {
	setUsernameRow db.SetUsernameRow
	setUsernameErr error
	updateRow      db.UpdateUserProfileRow
	updateErr      error
	lookupRows     []db.LookupUsersByUsernameRow
	lookupErr      error
}

func (m mockUserStore) SetUsername(context.Context, db.SetUsernameParams) (db.SetUsernameRow, error) {
	return m.setUsernameRow, m.setUsernameErr
}

func (m mockUserStore) UpdateUserProfile(context.Context, db.UpdateUserProfileParams) (db.UpdateUserProfileRow, error) {
	return m.updateRow, m.updateErr
}

func (m mockUserStore) LookupUsersByUsername(context.Context, string) ([]db.LookupUsersByUsernameRow, error) {
	return m.lookupRows, m.lookupErr
}

func TestUserHandlers(t *testing.T) {
	userID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	ctxWithUser := func(r *http.Request) *http.Request {
		return r.WithContext(auth.ContextWithUser(r.Context(), auth.SessionUser{
			UserID:      userID,
			Username:    "alice",
			DisplayName: "Alice",
			Email:       "alice@private.example",
		}))
	}

	t.Run("set username returns 409 on unique collision", func(t *testing.T) {
		h := NewHandler(mockUserStore{
			setUsernameErr: &pgconn.PgError{Code: "23505"},
		}, zap.NewNop())

		req := ctxWithUser(httptest.NewRequest(http.MethodPost, "/api/v1/users/username", bytes.NewBufferString(`{"username":"alice"}`)))
		rec := httptest.NewRecorder()
		h.SetUsername(rec, req)
		require.Equal(t, http.StatusConflict, rec.Code)
	})

	t.Run("set username rejects invalid characters", func(t *testing.T) {
		h := NewHandler(mockUserStore{}, zap.NewNop())
		req := ctxWithUser(httptest.NewRequest(http.MethodPost, "/api/v1/users/username", bytes.NewBufferString(`{"username":"bad name!"}`)))
		rec := httptest.NewRecorder()
		h.SetUsername(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("lookup never exposes email addresses", func(t *testing.T) {
		h := NewHandler(mockUserStore{
			lookupRows: []db.LookupUsersByUsernameRow{
				{
					ID:          userID,
					Username:    pgtype.Text{String: "alice", Valid: true},
					DisplayName: "Alice",
					AvatarUrl:   "https://example.com/a.png",
				},
			},
		}, zap.NewNop())

		req := ctxWithUser(httptest.NewRequest(http.MethodGet, "/api/v1/users/lookup?username=al", nil))
		rec := httptest.NewRecorder()
		h.Lookup(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		require.NotContains(t, rec.Body.String(), "email")

		var body map[string][]map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Len(t, body["users"], 1)
		require.Equal(t, "alice", body["users"][0]["username"])
	})

	t.Run("update profile rejects non-https avatar", func(t *testing.T) {
		h := NewHandler(mockUserStore{}, zap.NewNop())
		req := ctxWithUser(httptest.NewRequest(http.MethodPatch, "/api/v1/users/me", bytes.NewBufferString(`{"display_name":"Alice","avatar_url":"http://insecure.example/a.png"}`)))
		rec := httptest.NewRecorder()
		h.UpdateMe(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})
}
