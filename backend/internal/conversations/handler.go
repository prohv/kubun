package conversations

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

// Handler serves conversation and group membership endpoints.
type Handler struct {
	store Store
	log   *zap.Logger
}

// NewHandler creates a conversations Handler.
func NewHandler(store Store, log *zap.Logger) *Handler {
	return &Handler{store: store, log: log}
}

type conversationSummaryResponse struct {
	ID             string  `json:"id"`
	Type           string  `json:"type"`
	Name           string  `json:"name"`
	AvatarURL      string  `json:"avatar_url"`
	AIEnabled      bool    `json:"ai_enabled"`
	EncryptionMode string  `json:"encryption_mode"`
	MyRole         string  `json:"my_role"`
	UnreadCount    int64   `json:"unread_count"`
	PeerUsername   string  `json:"peer_username,omitempty"`
	PeerDisplay    string  `json:"peer_display_name,omitempty"`
	PeerAvatarURL  string  `json:"peer_avatar_url,omitempty"`
	CategoryID     *string `json:"category_id,omitempty"`
	CategoryName   string  `json:"category_name,omitempty"`
	UpdatedAt      string  `json:"updated_at"`
}

type conversationDetailResponse struct {
	ID             string `json:"id"`
	Type           string `json:"type"`
	Name           string `json:"name"`
	AvatarURL      string `json:"avatar_url"`
	AIEnabled      bool   `json:"ai_enabled"`
	EncryptionMode string `json:"encryption_mode"`
	MyRole         string `json:"my_role,omitempty"`
	UpdatedAt      string `json:"updated_at"`
}

// List returns the authenticated user's active conversations.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	rows, err := h.store.ListUserConversations(r.Context(), u.UserID)
	if err != nil {
		h.log.Error("failed to list conversations", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to list conversations")
		return
	}

	out := make([]conversationSummaryResponse, 0, len(rows))
	for _, row := range rows {
		var catID *string
		if row.CategoryID.Valid {
			s := row.CategoryID.String()
			catID = &s
		}
		out = append(out, conversationSummaryResponse{
			ID:             row.ID.String(),
			Type:           row.Type,
			Name:           row.Name,
			AvatarURL:      row.AvatarUrl,
			AIEnabled:      row.AiEnabled,
			EncryptionMode: row.EncryptionMode,
			MyRole:         row.MyRole,
			UnreadCount:    row.UnreadCount,
			PeerUsername:   row.PeerUsername,
			PeerDisplay:    row.PeerDisplayName,
			PeerAvatarURL:  row.PeerAvatarUrl,
			CategoryID:     catID,
			CategoryName:   row.CategoryName,
			UpdatedAt:      row.UpdatedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"conversations": out})
}

type createConversationRequest struct {
	Type      string   `json:"type" validate:"required,oneof=direct group"`
	PeerID    string   `json:"peer_id"`
	Name      string   `json:"name"`
	AvatarURL string   `json:"avatar_url" validate:"omitempty,url,max=512"`
	MemberIDs []string `json:"member_ids"`
}

// Create starts/reuses a 1:1 DM or creates a new group conversation.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req createConversationRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.Type == "direct" {
		peerID, err := parseUUID(req.PeerID)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "valid peer_id is required")
			return
		}
		if peerID == u.UserID {
			httpx.WriteError(w, http.StatusBadRequest, "cannot start a direct conversation with yourself")
			return
		}

		conv, err := h.store.CreateDirectConversation(r.Context(), u.UserID, peerID)
		if err != nil {
			if errors.Is(err, ErrUserNotFound) {
				httpx.WriteError(w, http.StatusNotFound, "user not found")
				return
			}
			h.log.Error("failed to create direct conversation", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to create conversation")
			return
		}

		httpx.WriteJSON(w, http.StatusCreated, map[string]any{
			"conversation": toDetailResponse(conv, "member"),
		})
		return
	}

	name := strings.TrimSpace(req.Name)
	if len(name) < 2 || len(name) > 80 {
		httpx.WriteError(w, http.StatusBadRequest, "group name must be 2-80 characters")
		return
	}

	avatarURL := strings.TrimSpace(req.AvatarURL)
	if avatarURL != "" && !strings.HasPrefix(avatarURL, "https://") {
		httpx.WriteError(w, http.StatusBadRequest, "avatar_url must use https")
		return
	}

	memberIDs := make([]pgtype.UUID, 0, len(req.MemberIDs))
	for _, raw := range req.MemberIDs {
		id, err := parseUUID(raw)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid member_ids entry")
			return
		}
		memberIDs = append(memberIDs, id)
	}

	conv, err := h.store.CreateGroupConversation(r.Context(), u.UserID, name, avatarURL, memberIDs)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "one or more members not found")
			return
		}
		h.log.Error("failed to create group conversation", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to create group")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"conversation": toDetailResponse(conv, "owner"),
	})
}

// Get returns conversation details if the caller is an active member.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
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

	row, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		h.log.Error("failed to get conversation", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"conversation": conversationDetailResponse{
			ID:             row.ID.String(),
			Type:           row.Type,
			Name:           row.Name,
			AvatarURL:      row.AvatarUrl,
			AIEnabled:      row.AiEnabled,
			EncryptionMode: row.EncryptionMode,
			MyRole:         row.MyRole,
			UpdatedAt:      row.UpdatedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
		},
	})
}

type updateConversationRequest struct {
	Name      string `json:"name" validate:"required,min=2,max=80"`
	AvatarURL string `json:"avatar_url" validate:"omitempty,url,max=512"`
}

// Update updates a group's name/avatar (owner or admin only).
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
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

	existing, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	if existing.Type != "group" {
		httpx.WriteError(w, http.StatusBadRequest, "direct conversations cannot be renamed")
		return
	}
	if existing.MyRole != "owner" && existing.MyRole != "admin" {
		httpx.WriteError(w, http.StatusForbidden, "admin or owner role required")
		return
	}

	var req updateConversationRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	avatarURL := strings.TrimSpace(req.AvatarURL)
	if avatarURL != "" && !strings.HasPrefix(avatarURL, "https://") {
		httpx.WriteError(w, http.StatusBadRequest, "avatar_url must use https")
		return
	}

	updated, err := h.store.UpdateConversation(r.Context(), convID, strings.TrimSpace(req.Name), avatarURL)
	if err != nil {
		h.log.Error("failed to update conversation", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to update conversation")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"conversation": toDetailResponse(updated, existing.MyRole),
	})
}

func toDetailResponse(conv db.Conversation, role string) conversationDetailResponse {
	return conversationDetailResponse{
		ID:             conv.ID.String(),
		Type:           conv.Type,
		Name:           conv.Name,
		AvatarURL:      conv.AvatarUrl,
		AIEnabled:      conv.AiEnabled,
		EncryptionMode: conv.EncryptionMode,
		MyRole:         role,
		UpdatedAt:      conv.UpdatedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
}

func parseUUID(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	err := id.Scan(strings.TrimSpace(raw))
	return id, err
}
