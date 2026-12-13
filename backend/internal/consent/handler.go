package consent

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

const currentConsentVersion int32 = 1

// Broadcaster delivers real-time events to active conversation members.
type Broadcaster interface {
	BroadcastToUsers(userIDs []pgtype.UUID, event any)
}

// Handler serves conversation AI settings and participant consent endpoints.
type Handler struct {
	store       Store
	broadcaster Broadcaster
	log         *zap.Logger
}

// NewHandler creates a consent Handler. broadcaster may be nil.
func NewHandler(store Store, broadcaster Broadcaster, log *zap.Logger) *Handler {
	return &Handler{store: store, broadcaster: broadcaster, log: log}
}

type aiSettingsResponse struct {
	ConversationID      string `json:"conversation_id"`
	Type                string `json:"type"`
	AIEnabled           bool   `json:"ai_enabled"`
	EncryptionMode      string `json:"encryption_mode"`
	ViewerRole          string `json:"viewer_role"`
	ViewerConsentStatus string `json:"viewer_consent_status"`
	ActiveMemberCount   int64  `json:"active_member_count"`
	GrantedMemberCount  int64  `json:"granted_member_count"`
	RevokedMemberCount  int64  `json:"revoked_member_count"`
}

func toAISettingsResponse(row db.GetConversationAISettingsRow) aiSettingsResponse {
	return aiSettingsResponse{
		ConversationID:      row.ConversationID.String(),
		Type:                row.Type,
		AIEnabled:           row.AiEnabled,
		EncryptionMode:      row.EncryptionMode,
		ViewerRole:          row.ViewerRole,
		ViewerConsentStatus: row.ViewerConsentStatus,
		ActiveMemberCount:   row.ActiveMemberCount,
		GrantedMemberCount:  row.GrantedMemberCount,
		RevokedMemberCount:  row.RevokedMemberCount,
	}
}

type updateAISettingsRequest struct {
	AIEnabled *bool `json:"ai_enabled" validate:"required"`
}

type recordConsentRequest struct {
	Status string `json:"status" validate:"required,oneof=granted revoked"`
}

func (h *Handler) handleStoreError(w http.ResponseWriter, err error, action string) {
	switch {
	case errors.Is(err, ErrNotMember):
		httpx.WriteError(w, http.StatusNotFound, "conversation not found")
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, ErrE2EEConflict):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	default:
		h.log.Error("consent handler error", zap.String("action", action), zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "internal error")
	}
}

// GetAISettings returns the conversation AI state and participant consent counts.
func (h *Handler) GetAISettings(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var convID pgtype.UUID
	if err := convID.Scan(chi.URLParam(r, "id")); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	row, err := h.store.GetAISettings(r.Context(), convID, u.UserID)
	if err != nil {
		h.handleStoreError(w, err, "get_ai_settings")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ai_settings": toAISettingsResponse(row)})
}

// UpdateAISettings toggles ai_enabled on a conversation (RBAC + E2EE enforced).
func (h *Handler) UpdateAISettings(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var convID pgtype.UUID
	if err := convID.Scan(chi.URLParam(r, "id")); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	var req updateAISettingsRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		return
	}

	updated, memberIDs, err := h.store.UpdateAIEnabled(r.Context(), convID, u.UserID, *req.AIEnabled)
	if err != nil {
		h.handleStoreError(w, err, "update_ai_settings")
		return
	}

	if h.broadcaster != nil && len(memberIDs) > 0 {
		h.broadcaster.BroadcastToUsers(memberIDs, map[string]any{
			"type": "conversation.ai_updated",
			"payload": map[string]any{
				"conversation_id": updated.ID.String(),
				"ai_enabled":      updated.AiEnabled,
			},
		})
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"conversation_id": updated.ID.String(),
		"type":            updated.Type,
		"ai_enabled":      updated.AiEnabled,
		"encryption_mode": updated.EncryptionMode,
	})
}

// RecordConsent grants or revokes the authenticated user's AI consent in a conversation.
func (h *Handler) RecordConsent(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var convID pgtype.UUID
	if err := convID.Scan(chi.URLParam(r, "id")); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}

	var req recordConsentRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		return
	}

	settings, memberIDs, err := h.store.RecordConsent(r.Context(), convID, u.UserID, req.Status, currentConsentVersion)
	if err != nil {
		h.handleStoreError(w, err, "record_consent")
		return
	}

	resp := toAISettingsResponse(settings)
	if h.broadcaster != nil && len(memberIDs) > 0 {
		h.broadcaster.BroadcastToUsers(memberIDs, map[string]any{
			"type": "conversation.consent_updated",
			"payload": map[string]any{
				"conversation_id":      resp.ConversationID,
				"ai_enabled":           resp.AIEnabled,
				"active_member_count":  resp.ActiveMemberCount,
				"granted_member_count": resp.GrantedMemberCount,
				"revoked_member_count": resp.RevokedMemberCount,
			},
		})
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"ai_settings": resp})
}
