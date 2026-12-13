package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

// AuthRepository abstracts auth database operations for handler testing.
type AuthRepository interface {
	UpsertGoogleUser(ctx context.Context, claims OIDCClaims) (db.CreateUserFromOAuthRow, error)
	CreateSession(ctx context.Context, userID pgtype.UUID, tokenHash string, expiresAt time.Time) error
	RevokeSession(ctx context.Context, tokenHash string) error
}

// PGAuthRepository implements AuthRepository backed by pgxpool and sqlc.
type PGAuthRepository struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGAuthRepository constructs a PostgreSQL-backed AuthRepository.
func NewPGAuthRepository(pool *pgxpool.Pool) *PGAuthRepository {
	return &PGAuthRepository{
		pool:    pool,
		queries: db.New(pool),
	}
}

// UpsertGoogleUser finds or creates a user and links their Google OAuth account atomically.
func (r *PGAuthRepository) UpsertGoogleUser(ctx context.Context, claims OIDCClaims) (db.CreateUserFromOAuthRow, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return db.CreateUserFromOAuthRow{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := r.queries.WithTx(tx)

	existing, err := q.GetOAuthAccount(ctx, db.GetOAuthAccountParams{
		Provider:        "google",
		ProviderSubject: claims.Subject,
	})
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return db.CreateUserFromOAuthRow{}, err
		}
		return db.CreateUserFromOAuthRow{
			ID:          existing.ID,
			Username:    existing.Username,
			DisplayName: existing.DisplayName,
			Email:       existing.Email,
			AvatarUrl:   existing.AvatarUrl,
		}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.CreateUserFromOAuthRow{}, err
	}

	var user db.CreateUserFromOAuthRow
	byEmail, err := q.GetUserByEmail(ctx, claims.Email)
	if err == nil {
		user = db.CreateUserFromOAuthRow{
			ID:          byEmail.ID,
			Username:    byEmail.Username,
			DisplayName: byEmail.DisplayName,
			Email:       byEmail.Email,
			AvatarUrl:   byEmail.AvatarUrl,
		}
	} else if errors.Is(err, pgx.ErrNoRows) {
		user, err = q.CreateUserFromOAuth(ctx, db.CreateUserFromOAuthParams{
			Email:       claims.Email,
			DisplayName: claims.Name,
			AvatarUrl:   claims.Picture,
		})
		if err != nil {
			return db.CreateUserFromOAuthRow{}, err
		}
	} else {
		return db.CreateUserFromOAuthRow{}, err
	}

	if err := q.CreateOAuthAccount(ctx, db.CreateOAuthAccountParams{
		UserID:          user.ID,
		Provider:        "google",
		ProviderSubject: claims.Subject,
	}); err != nil {
		return db.CreateUserFromOAuthRow{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return db.CreateUserFromOAuthRow{}, err
	}
	return user, nil
}

// CreateSession stores a hashed session token in PostgreSQL.
func (r *PGAuthRepository) CreateSession(ctx context.Context, userID pgtype.UUID, tokenHash string, expiresAt time.Time) error {
	_, err := r.queries.CreateSession(ctx, db.CreateSessionParams{
		UserID:    userID,
		TokenHash: tokenHash,
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	return err
}

// RevokeSession marks a session token hash as revoked.
func (r *PGAuthRepository) RevokeSession(ctx context.Context, tokenHash string) error {
	return r.queries.RevokeSessionByTokenHash(ctx, tokenHash)
}

// Handler serves authentication endpoints.
type Handler struct {
	repo           AuthRepository
	oidc           OIDCProvider
	log            *zap.Logger
	sessionSecret  string
	frontendOrigin string
	isProd         bool
}

// NewHandler creates an auth Handler. oidc may be nil if Google OAuth is not configured.
func NewHandler(repo AuthRepository, oidc OIDCProvider, log *zap.Logger, sessionSecret, frontendOrigin string, isProd bool) *Handler {
	return &Handler{
		repo:           repo,
		oidc:           oidc,
		log:            log,
		sessionSecret:  sessionSecret,
		frontendOrigin: frontendOrigin,
		isProd:         isProd,
	}
}

// GoogleLogin initiates the Google OAuth 2.0 / OIDC flow.
func (h *Handler) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "google oauth is not configured")
		return
	}

	state, _, err := GenerateToken()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed to start login")
		return
	}
	nonce, _, err := GenerateToken()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed to start login")
		return
	}

	SetOAuthStateCookie(w, h.sessionSecret, state, nonce, h.isProd)
	http.Redirect(w, r, h.oidc.AuthCodeURL(state, nonce), http.StatusFound)
}

// GoogleCallback validates state/nonce/ID-token, creates a DB session, and sets the HttpOnly cookie.
func (h *Handler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "google oauth is not configured")
		return
	}

	expectedState, expectedNonce, err := VerifyOAuthStateCookie(w, r, h.sessionSecret, h.isProd)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid oauth state")
		return
	}

	queryState := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	if queryState == "" || queryState != expectedState || code == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid oauth callback parameters")
		return
	}

	claims, err := h.oidc.ExchangeAndVerify(r.Context(), code, expectedNonce)
	if err != nil {
		h.log.Warn("google oidc verification failed", zap.Error(err))
		httpx.WriteError(w, http.StatusUnauthorized, "google authentication failed")
		return
	}

	user, err := h.repo.UpsertGoogleUser(r.Context(), claims)
	if err != nil {
		h.log.Error("failed to upsert oauth user", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to complete sign in")
		return
	}

	rawToken, tokenHash, err := GenerateToken()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	expiresAt := time.Now().UTC().Add(SessionTTL)
	if err := h.repo.CreateSession(r.Context(), user.ID, tokenHash, expiresAt); err != nil {
		h.log.Error("failed to persist session", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to create session")
		return
	}

	SetSessionCookie(w, rawToken, expiresAt, h.isProd)
	http.Redirect(w, r, h.frontendOrigin, http.StatusFound)
}

type sessionUserResponse struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	DisplayName   string `json:"display_name"`
	Email         string `json:"email"`
	AvatarURL     string `json:"avatar_url"`
	NeedsUsername bool   `json:"needs_username"`
}

// GetSession returns the currently authenticated user's session state.
func (h *Handler) GetSession(w http.ResponseWriter, r *http.Request) {
	u, ok := UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": sessionUserResponse{
			ID:            u.UserID.String(),
			Username:      u.Username,
			DisplayName:   u.DisplayName,
			Email:         u.Email,
			AvatarURL:     u.AvatarURL,
			NeedsUsername: u.Username == "",
		},
	})
}

// Logout revokes the current session in PostgreSQL and clears the session cookie.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		if err := h.repo.RevokeSession(r.Context(), HashToken(c.Value)); err != nil {
			h.log.Warn("failed to revoke session", zap.Error(err))
		}
	}
	ClearSessionCookie(w, h.isProd)
	w.WriteHeader(http.StatusNoContent)
}
