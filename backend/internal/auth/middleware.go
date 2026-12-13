package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/platform/db"
)

type ctxKey struct{}

// SessionUser represents the authenticated user loaded from a verified session.
type SessionUser struct {
	SessionID   pgtype.UUID
	UserID      pgtype.UUID
	Username    string
	DisplayName string
	Email       string
	AvatarURL   string
}

// SessionStore abstracts active session lookup for middleware testing.
type SessionStore interface {
	GetActiveSessionWithUser(ctx context.Context, tokenHash string) (db.GetActiveSessionWithUserRow, error)
}

// UserFromContext extracts the authenticated SessionUser if present.
func UserFromContext(ctx context.Context) (SessionUser, bool) {
	u, ok := ctx.Value(ctxKey{}).(SessionUser)
	return u, ok
}

// ContextWithUser returns a child context carrying the authenticated SessionUser.
func ContextWithUser(ctx context.Context, u SessionUser) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// RequireAuth validates the HttpOnly session cookie against PostgreSQL and rejects unauthenticated requests.
func RequireAuth(store SessionStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(SessionCookieName)
			if err != nil || strings.TrimSpace(c.Value) == "" {
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}

			row, err := store.GetActiveSessionWithUser(r.Context(), HashToken(c.Value))
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid or expired session")
				return
			}

			username := ""
			if row.Username.Valid {
				username = row.Username.String
			}

			user := SessionUser{
				SessionID:   row.SessionID,
				UserID:      row.UserID,
				Username:    username,
				DisplayName: row.DisplayName,
				Email:       row.Email,
				AvatarURL:   row.AvatarUrl,
			}
			next.ServeHTTP(w, r.WithContext(ContextWithUser(r.Context(), user)))
		})
	}
}

// RequireOnboarded ensures the authenticated user has completed username onboarding.
func RequireOnboarded(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok || u.Username == "" {
			writeError(w, http.StatusForbidden, "username onboarding required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CSRFMiddleware enforces Origin/Referer matching on state-changing requests to protect cookie auth.
func CSRFMiddleware(allowedOrigin string) func(http.Handler) http.Handler {
	normalizedAllowed := strings.TrimRight(allowedOrigin, "/")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}

			origin := strings.TrimRight(r.Header.Get("Origin"), "/")
			if origin == "" {
				if ref := r.Header.Get("Referer"); ref != "" {
					if u, err := url.Parse(ref); err == nil && u.Scheme != "" && u.Host != "" {
						origin = u.Scheme + "://" + u.Host
					}
				}
			}

			if origin == "" || origin != normalizedAllowed {
				writeError(w, http.StatusForbidden, "csrf origin check failed")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
