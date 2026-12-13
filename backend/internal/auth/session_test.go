package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
)

type mockSessionStore struct {
	row db.GetActiveSessionWithUserRow
	err error
}

func (m mockSessionStore) GetActiveSessionWithUser(context.Context, string) (db.GetActiveSessionWithUserRow, error) {
	return m.row, m.err
}

func TestTokenGenerationAndOAuthState(t *testing.T) {
	raw, hash, err := GenerateToken()
	require.NoError(t, err)
	require.NotEmpty(t, raw)
	require.Equal(t, HashToken(raw), hash)
	require.NotEqual(t, raw, hash)

	rec := httptest.NewRecorder()
	SetOAuthStateCookie(rec, "test-secret", "state123", "nonce456", false)
	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/callback", nil)
	req.AddCookie(cookies[0])

	state, nonce, err := VerifyOAuthStateCookie(httptest.NewRecorder(), req, "test-secret", false)
	require.NoError(t, err)
	require.Equal(t, "state123", state)
	require.Equal(t, "nonce456", nonce)

	// Tampered secret fails verification.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/callback", nil)
	req2.AddCookie(cookies[0])
	_, _, err = VerifyOAuthStateCookie(httptest.NewRecorder(), req2, "wrong-secret", false)
	require.Error(t, err)
}

func TestRequireAuthAndCSRF(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	t.Run("missing cookie returns 401", func(t *testing.T) {
		mw := RequireAuth(mockSessionStore{err: errors.New("not found")})
		rec := httptest.NewRecorder()
		mw(okHandler).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("valid cookie attaches user and RequireOnboarded checks username", func(t *testing.T) {
		store := mockSessionStore{
			row: db.GetActiveSessionWithUserRow{
				UserID:   pgtype.UUID{Valid: true},
				Username: pgtype.Text{String: "", Valid: false},
			},
		}
		mw := RequireAuth(store)(RequireOnboarded(okHandler))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw-token"})
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)

		store.row.Username = pgtype.Text{String: "alice", Valid: true}
		mw2 := RequireAuth(store)(RequireOnboarded(okHandler))
		rec2 := httptest.NewRecorder()
		mw2.ServeHTTP(rec2, req)
		require.Equal(t, http.StatusOK, rec2.Code)
	})

	t.Run("CSRF blocks cross-origin POST and allows matching origin", func(t *testing.T) {
		csrf := CSRFMiddleware("http://localhost:5173")(okHandler)

		badReq := httptest.NewRequest(http.MethodPost, "/", nil)
		badReq.Header.Set("Origin", "https://evil.example")
		badRec := httptest.NewRecorder()
		csrf.ServeHTTP(badRec, badReq)
		require.Equal(t, http.StatusForbidden, badRec.Code)

		goodReq := httptest.NewRequest(http.MethodPost, "/", nil)
		goodReq.Header.Set("Origin", "http://localhost:5173")
		goodRec := httptest.NewRecorder()
		csrf.ServeHTTP(goodRec, goodReq)
		require.Equal(t, http.StatusOK, goodRec.Code)
	})
}
