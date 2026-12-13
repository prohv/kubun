package users

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{3,24}$`)

// Store abstracts user queries for handler testing.
type Store interface {
	SetUsername(ctx context.Context, arg db.SetUsernameParams) (db.SetUsernameRow, error)
	UpdateUserProfile(ctx context.Context, arg db.UpdateUserProfileParams) (db.UpdateUserProfileRow, error)
	LookupUsersByUsername(ctx context.Context, query string) ([]db.LookupUsersByUsernameRow, error)
}

// Handler serves user profile, onboarding, and lookup endpoints.
type Handler struct {
	store Store
	log   *zap.Logger
}

// NewHandler creates a users Handler.
func NewHandler(store Store, log *zap.Logger) *Handler {
	return &Handler{store: store, log: log}
}

type setUsernameRequest struct {
	Username string `json:"username" validate:"required,min=3,max=24"`
}

type privateUserResponse struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	DisplayName   string `json:"display_name"`
	Email         string `json:"email"`
	AvatarURL     string `json:"avatar_url"`
	NeedsUsername bool   `json:"needs_username"`
}

type publicUserResponse struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
}

// SetUsername completes onboarding by claiming a case-insensitive unique username.
func (h *Handler) SetUsername(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req setUsernameRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	username := strings.TrimSpace(req.Username)
	if !usernamePattern.MatchString(username) {
		httpx.WriteError(w, http.StatusBadRequest, "username must be 3-24 characters (letters, numbers, underscore)")
		return
	}

	row, err := h.store.SetUsername(r.Context(), db.SetUsernameParams{
		ID:       u.UserID,
		Username: pgtype.Text{String: username, Valid: true},
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			httpx.WriteError(w, http.StatusConflict, "username is already taken")
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusConflict, "username is already set")
			return
		}
		h.log.Error("failed to set username", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to set username")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": privateUserResponse{
			ID:            row.ID.String(),
			Username:      row.Username.String,
			DisplayName:   row.DisplayName,
			Email:         row.Email,
			AvatarURL:     row.AvatarUrl,
			NeedsUsername: false,
		},
	})
}

// GetMe returns the authenticated user's full profile.
func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": privateUserResponse{
			ID:            u.UserID.String(),
			Username:      u.Username,
			DisplayName:   u.DisplayName,
			Email:         u.Email,
			AvatarURL:     u.AvatarURL,
			NeedsUsername: u.Username == "",
		},
	})
}

type updateProfileRequest struct {
	DisplayName string `json:"display_name" validate:"required,min=1,max=60"`
	AvatarURL   string `json:"avatar_url" validate:"omitempty,url,max=512"`
}

// UpdateMe updates the authenticated user's display name and avatar URL.
func (h *Handler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req updateProfileRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	avatarURL := strings.TrimSpace(req.AvatarURL)
	if avatarURL != "" && !strings.HasPrefix(avatarURL, "https://") {
		httpx.WriteError(w, http.StatusBadRequest, "avatar_url must use https")
		return
	}

	row, err := h.store.UpdateUserProfile(r.Context(), db.UpdateUserProfileParams{
		ID:          u.UserID,
		DisplayName: strings.TrimSpace(req.DisplayName),
		AvatarUrl:   avatarURL,
	})
	if err != nil {
		h.log.Error("failed to update profile", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to update profile")
		return
	}

	username := ""
	if row.Username.Valid {
		username = row.Username.String
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": privateUserResponse{
			ID:            row.ID.String(),
			Username:      username,
			DisplayName:   row.DisplayName,
			Email:         row.Email,
			AvatarURL:     row.AvatarUrl,
			NeedsUsername: username == "",
		},
	})
}

// Lookup searches users by username prefix without ever exposing email addresses.
func (h *Handler) Lookup(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("username"))
	if len(query) < 2 || len(query) > 24 {
		httpx.WriteError(w, http.StatusBadRequest, "username query must be 2-24 characters")
		return
	}

	rows, err := h.store.LookupUsersByUsername(r.Context(), query)
	if err != nil {
		h.log.Error("failed to lookup users", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to lookup users")
		return
	}

	users := make([]publicUserResponse, 0, len(rows))
	for _, row := range rows {
		users = append(users, publicUserResponse{
			ID:          row.ID.String(),
			Username:    row.Username.String,
			DisplayName: row.DisplayName,
			AvatarURL:   row.AvatarUrl,
		})
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"users": users})
}
