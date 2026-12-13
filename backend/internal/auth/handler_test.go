package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type mockOIDC struct {
	authURL string
	claims  OIDCClaims
	err     error
}

func (m mockOIDC) AuthCodeURL(state, nonce string) string {
	return m.authURL + "?state=" + state + "&nonce=" + nonce
}

func (m mockOIDC) ExchangeAndVerify(context.Context, string, string) (OIDCClaims, error) {
	return m.claims, m.err
}

type mockAuthRepo struct {
	user           db.CreateUserFromOAuthRow
	upsertErr      error
	createSessErr  error
	revokedHash    string
	createdSessCnt int
}

func (m *mockAuthRepo) UpsertGoogleUser(context.Context, OIDCClaims) (db.CreateUserFromOAuthRow, error) {
	return m.user, m.upsertErr
}

func (m *mockAuthRepo) CreateSession(_ context.Context, _ pgtype.UUID, _ string, _ time.Time) error {
	m.createdSessCnt++
	return m.createSessErr
}

func (m *mockAuthRepo) RevokeSession(_ context.Context, tokenHash string) error {
	m.revokedHash = tokenHash
	return nil
}

func TestGoogleOAuthFlow(t *testing.T) {
	t.Run("returns 503 when OIDC is not configured", func(t *testing.T) {
		h := NewHandler(&mockAuthRepo{}, nil, zap.NewNop(), "secret", "http://localhost:5173", false)
		rec := httptest.NewRecorder()
		h.GoogleLogin(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/google", nil))
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	})

	t.Run("login sets state cookie and callback creates session", func(t *testing.T) {
		repo := &mockAuthRepo{
			user: db.CreateUserFromOAuthRow{
				ID:    pgtype.UUID{Bytes: [16]byte{1}, Valid: true},
				Email: "alice@example.com",
			},
		}
		oidc := mockOIDC{
			authURL: "https://accounts.google.com/o/oauth2/v2/auth",
			claims:  OIDCClaims{Subject: "sub-1", Email: "alice@example.com", EmailVerified: true},
		}
		h := NewHandler(repo, oidc, zap.NewNop(), "secret-key", "http://localhost:5173", false)

		loginRec := httptest.NewRecorder()
		h.GoogleLogin(loginRec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/google", nil))
		require.Equal(t, http.StatusFound, loginRec.Code)

		stateCookies := loginRec.Result().Cookies()
		require.Len(t, stateCookies, 1)

		loc, err := loginRec.Result().Location()
		require.NoError(t, err)
		state := loc.Query().Get("state")

		// Bad state fails callback.
		badReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/callback?state=wrong&code=abc", nil)
		badReq.AddCookie(stateCookies[0])
		badRec := httptest.NewRecorder()
		h.GoogleCallback(badRec, badReq)
		require.Equal(t, http.StatusBadRequest, badRec.Code)

		// Valid state + code sets session cookie and redirects to frontend.
		cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/callback?state="+state+"&code=abc", nil)
		cbReq.AddCookie(stateCookies[0])
		cbRec := httptest.NewRecorder()
		h.GoogleCallback(cbRec, cbReq)
		require.Equal(t, http.StatusFound, cbRec.Code)
		require.Equal(t, 1, repo.createdSessCnt)

		var foundSession bool
		for _, c := range cbRec.Result().Cookies() {
			if c.Name == SessionCookieName && c.Value != "" {
				foundSession = true
				require.True(t, c.HttpOnly)
			}
		}
		require.True(t, foundSession)
	})

	t.Run("failed OIDC verification returns 401", func(t *testing.T) {
		oidc := mockOIDC{authURL: "https://accounts.google.com", err: errors.New("bad token")}
		h := NewHandler(&mockAuthRepo{}, oidc, zap.NewNop(), "secret-key", "http://localhost:5173", false)

		loginRec := httptest.NewRecorder()
		h.GoogleLogin(loginRec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/google", nil))
		loc, _ := loginRec.Result().Location()
		state := loc.Query().Get("state")

		cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/callback?state="+state+"&code=abc", nil)
		cbReq.AddCookie(loginRec.Result().Cookies()[0])
		cbRec := httptest.NewRecorder()
		h.GoogleCallback(cbRec, cbReq)
		require.Equal(t, http.StatusUnauthorized, cbRec.Code)
	})

	t.Run("logout revokes hashed token and clears cookie", func(t *testing.T) {
		repo := &mockAuthRepo{}
		h := NewHandler(repo, nil, zap.NewNop(), "secret", "http://localhost:5173", false)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "raw-sess-token"})
		rec := httptest.NewRecorder()
		h.Logout(rec, req)

		require.Equal(t, http.StatusNoContent, rec.Code)
		require.Equal(t, HashToken("raw-sess-token"), repo.revokedHash)
	})
}
