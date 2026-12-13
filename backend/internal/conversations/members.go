package conversations

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

type memberResponse struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
	Role        string `json:"role"`
	JoinedAt    string `json:"joined_at"`
}

// ListMembers returns active members of a conversation (never exposing email).
func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	convID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	if _, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	rows, err := h.store.ListConversationMembers(r.Context(), convID)
	if err != nil {
		h.log.Error("failed to list members", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to list members")
		return
	}

	members := make([]memberResponse, 0, len(rows))
	for _, row := range rows {
		username := ""
		if row.Username.Valid {
			username = row.Username.String
		}
		members = append(members, memberResponse{
			UserID:      row.UserID.String(),
			Username:    username,
			DisplayName: row.DisplayName,
			AvatarURL:   row.AvatarUrl,
			Role:        row.Role,
			JoinedAt:    row.JoinedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"members": members})
}

type addMemberRequest struct {
	UserID string `json:"user_id" validate:"required"`
}

// AddMember adds a user to a group (owner or admin only).
func (h *Handler) AddMember(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	convID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	conv, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	if conv.Type != "group" {
		httpx.WriteError(w, http.StatusBadRequest, "cannot add members to a direct conversation")
		return
	}
	if conv.MyRole != "owner" && conv.MyRole != "admin" {
		httpx.WriteError(w, http.StatusForbidden, "admin or owner role required")
		return
	}

	var req addMemberRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	targetID, err := parseUUID(req.UserID)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid user_id")
		return
	}

	if err := h.store.AddGroupMember(r.Context(), convID, targetID); err != nil {
		if errors.Is(err, ErrUserNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "user not found")
			return
		}
		h.log.Error("failed to add member", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to add member")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

type updateRoleRequest struct {
	Role string `json:"role" validate:"required,oneof=owner admin member"`
}

// UpdateMemberRole promotes or demotes a group member (owner only).
func (h *Handler) UpdateMemberRole(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	convID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}
	targetID, err := parseUUID(chi.URLParam(r, "userId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	conv, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	if conv.Type != "group" {
		httpx.WriteError(w, http.StatusBadRequest, "roles only apply to group conversations")
		return
	}
	if conv.MyRole != "owner" {
		httpx.WriteError(w, http.StatusForbidden, "owner role required")
		return
	}

	var req updateRoleRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.store.UpdateMemberRole(r.Context(), convID, targetID, req.Role); err != nil {
		switch {
		case errors.Is(err, ErrUserNotFound):
			httpx.WriteError(w, http.StatusNotFound, "member not found")
		case errors.Is(err, ErrInvalidAction):
			httpx.WriteError(w, http.StatusConflict, "cannot demote the last group owner")
		default:
			h.log.Error("failed to update member role", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to update role")
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// RemoveMember removes another member from a group respecting RBAC hierarchy.
func (h *Handler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	convID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}
	targetID, err := parseUUID(chi.URLParam(r, "userId"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	if targetID == u.UserID {
		httpx.WriteError(w, http.StatusBadRequest, "use /leave to exit the group")
		return
	}

	conv, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	if conv.Type != "group" {
		httpx.WriteError(w, http.StatusBadRequest, "cannot remove members from a direct conversation")
		return
	}
	if conv.MyRole != "owner" && conv.MyRole != "admin" {
		httpx.WriteError(w, http.StatusForbidden, "admin or owner role required")
		return
	}

	target, err := h.store.GetActiveMember(r.Context(), convID, targetID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "member not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load member")
		return
	}

	if conv.MyRole == "admin" && target.Role != "member" {
		httpx.WriteError(w, http.StatusForbidden, "admins can only remove regular members")
		return
	}

	if err := h.store.RemoveMember(r.Context(), convID, targetID, false); err != nil {
		switch {
		case errors.Is(err, ErrForbidden):
			httpx.WriteError(w, http.StatusForbidden, "cannot remove group owner")
		case errors.Is(err, ErrUserNotFound):
			httpx.WriteError(w, http.StatusNotFound, "member not found")
		default:
			h.log.Error("failed to remove member", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to remove member")
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Leave exits a group conversation (blocks sole owner while other members remain).
func (h *Handler) Leave(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	convID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	conv, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	if conv.Type != "group" {
		httpx.WriteError(w, http.StatusBadRequest, "cannot leave a direct conversation")
		return
	}

	if err := h.store.RemoveMember(r.Context(), convID, u.UserID, true); err != nil {
		if errors.Is(err, ErrInvalidAction) {
			httpx.WriteError(w, http.StatusConflict, "transfer ownership before leaving the group")
			return
		}
		h.log.Error("failed to leave group", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to leave group")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
