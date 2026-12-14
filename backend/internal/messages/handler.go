package messages

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

const (
	maxMessageRunes    = 4000
	maxCiphertextRunes = 16384
)

// Broadcaster delivers real-time events to active conversation members.
type Broadcaster interface {
	BroadcastToUsers(userIDs []pgtype.UUID, event any)
}

// Handler serves messaging and read-state endpoints.
type Handler struct {
	store       Store
	broadcaster Broadcaster
	log         *zap.Logger
}

// NewHandler creates a messages Handler. broadcaster may be nil.
func NewHandler(store Store, broadcaster Broadcaster, log *zap.Logger) *Handler {
	return &Handler{store: store, broadcaster: broadcaster, log: log}
}

type messageResponse struct {
	ID               string  `json:"id"`
	ConversationID   string  `json:"conversation_id"`
	SenderID         string  `json:"sender_id"`
	SenderUsername   string  `json:"sender_username,omitempty"`
	SenderDisplay    string  `json:"sender_display_name,omitempty"`
	SenderAvatarURL  string  `json:"sender_avatar_url,omitempty"`
	SequenceNumber   int64   `json:"sequence_number"`
	MessageType      string  `json:"message_type"`
	Body             string  `json:"body"`
	ReplyToMessageID *string `json:"reply_to_message_id,omitempty"`
	EncryptionMode   string  `json:"encryption_mode"`
	E2EEEpoch        *int64  `json:"e2ee_epoch,omitempty"`
	SenderDeviceID   *string `json:"sender_device_id,omitempty"`
	CreatedAt        string  `json:"created_at"`
	EditedAt         *string `json:"edited_at,omitempty"`
	DeletedAt        *string `json:"deleted_at,omitempty"`
}

type wsEvent struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// List returns cursor-paginated message history for an active conversation member.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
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

	var beforeSeq int64
	if raw := strings.TrimSpace(r.URL.Query().Get("before_seq")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid before_seq")
			return
		}
		beforeSeq = v
	}

	rows, err := h.store.ListMessages(r.Context(), convID, u.UserID, beforeSeq)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		h.log.Error("failed to list messages", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load messages")
		return
	}

	out := make([]messageResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, messageRowToResponse(row))
	}

	var nextBefore *int64
	if len(rows) == 50 {
		last := rows[len(rows)-1].SequenceNumber
		nextBefore = &last
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"messages":        out,
		"next_before_seq": nextBefore,
	})
}

type sendMessageRequest struct {
	Body             string `json:"body" validate:"required"`
	ReplyToMessageID string `json:"reply_to_message_id"`
	EncryptionMode   string `json:"encryption_mode"`
	E2EEEpoch        *int64 `json:"e2ee_epoch"`
	SenderDeviceID   string `json:"sender_device_id"`
}

// Send persists a new message atomically and broadcasts it to active members.
func (h *Handler) Send(w http.ResponseWriter, r *http.Request) {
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

	var req sendMessageRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	encMode := strings.TrimSpace(req.EncryptionMode)
	if encMode == "" {
		encMode = "server_managed"
	}
	if encMode != "server_managed" && encMode != "e2ee" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid encryption_mode")
		return
	}

	body := strings.TrimSpace(req.Body)
	maxRunes := maxMessageRunes
	if encMode == "e2ee" {
		maxRunes = maxCiphertextRunes
	}
	if body == "" || utf8.RuneCountInString(body) > maxRunes {
		httpx.WriteError(w, http.StatusBadRequest, "message body length out of bounds")
		return
	}

	var replyTo pgtype.UUID
	if strings.TrimSpace(req.ReplyToMessageID) != "" {
		replyTo, err = parseUUID(req.ReplyToMessageID)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid reply_to_message_id")
			return
		}
	}

	var senderDevID pgtype.UUID
	var epoch pgtype.Int8
	if encMode == "e2ee" {
		if req.E2EEEpoch == nil || *req.E2EEEpoch < 1 {
			httpx.WriteError(w, http.StatusBadRequest, "valid e2ee_epoch is required for e2ee messages")
			return
		}
		epoch = pgtype.Int8{Int64: *req.E2EEEpoch, Valid: true}
		senderDevID, err = parseUUID(req.SenderDeviceID)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "valid sender_device_id is required for e2ee messages")
			return
		}
	}

	msg, memberIDs, err := h.store.SendMessage(r.Context(), convID, u.UserID, SendParams{
		Body:           body,
		ReplyTo:        replyTo,
		EncryptionMode: encMode,
		E2EEEpoch:      epoch,
		SenderDeviceID: senderDevID,
	})
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
		case errors.Is(err, ErrInvalidReplyTo):
			httpx.WriteError(w, http.StatusBadRequest, "reply_to_message_id not found in this conversation")
		case errors.Is(err, ErrE2EERequired), errors.Is(err, ErrE2EEConflict):
			httpx.WriteError(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrInvalidDevice):
			httpx.WriteError(w, http.StatusForbidden, err.Error())
		default:
			h.log.Error("failed to send message", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to send message")
		}
		return
	}

	resp := dbMessageToResponse(msg, u)
	if h.broadcaster != nil {
		h.broadcaster.BroadcastToUsers(memberIDs, wsEvent{
			Type:    "message.created",
			Payload: resp,
		})
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"message": resp})
}

type editMessageRequest struct {
	Body string `json:"body" validate:"required"`
}

// Edit updates a message's body (sender and active member only).
func (h *Handler) Edit(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	msgID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid message id")
		return
	}

	var req editMessageRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	body := strings.TrimSpace(req.Body)
	if body == "" || utf8.RuneCountInString(body) > maxMessageRunes {
		httpx.WriteError(w, http.StatusBadRequest, "message body must be 1-4000 characters")
		return
	}

	msg, memberIDs, err := h.store.EditMessage(r.Context(), msgID, u.UserID, body)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.WriteError(w, http.StatusNotFound, "message not found")
		case errors.Is(err, ErrForbidden):
			httpx.WriteError(w, http.StatusForbidden, "you can only edit your own messages")
		case errors.Is(err, ErrAlreadyDeleted):
			httpx.WriteError(w, http.StatusConflict, "deleted messages cannot be edited")
		default:
			h.log.Error("failed to edit message", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to edit message")
		}
		return
	}

	resp := dbMessageToResponse(msg, u)
	if h.broadcaster != nil {
		h.broadcaster.BroadcastToUsers(memberIDs, wsEvent{
			Type:    "message.updated",
			Payload: resp,
		})
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"message": resp})
}

// Delete soft-deletes a message (sender and active member only).
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	msgID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid message id")
		return
	}

	msg, memberIDs, err := h.store.DeleteMessage(r.Context(), msgID, u.UserID)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.WriteError(w, http.StatusNotFound, "message not found")
		case errors.Is(err, ErrForbidden):
			httpx.WriteError(w, http.StatusForbidden, "you can only delete your own messages")
		case errors.Is(err, ErrAlreadyDeleted):
			httpx.WriteError(w, http.StatusConflict, "message already deleted")
		default:
			h.log.Error("failed to delete message", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to delete message")
		}
		return
	}

	resp := dbMessageToResponse(msg, u)
	if h.broadcaster != nil {
		h.broadcaster.BroadcastToUsers(memberIDs, wsEvent{
			Type:    "message.deleted",
			Payload: resp,
		})
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"message": resp})
}

type markReadRequest struct {
	MessageID string `json:"message_id"`
}

// MarkRead advances the user's read cursor monotonically and idempotently.
func (h *Handler) MarkRead(w http.ResponseWriter, r *http.Request) {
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

	var req markReadRequest
	if r.ContentLength > 0 {
		if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	var msgID pgtype.UUID
	if strings.TrimSpace(req.MessageID) != "" {
		msgID, err = parseUUID(req.MessageID)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid message_id")
			return
		}
	}

	unread, err := h.store.MarkRead(r.Context(), convID, u.UserID, msgID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "conversation or message not found")
			return
		}
		h.log.Error("failed to mark read", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to mark as read")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"unread_count": unread})
}

// GetUnread returns the caller's unread count for a conversation.
func (h *Handler) GetUnread(w http.ResponseWriter, r *http.Request) {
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

	row, err := h.store.GetUnread(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		h.log.Error("failed to get unread count", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load unread state")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"unread_count":  row.UnreadCount,
		"last_sequence": row.LastSequence,
	})
}

func messageRowToResponse(row db.ListMessagesBeforeRow) messageResponse {
	return messageResponse{
		ID:               row.ID.String(),
		ConversationID:   row.ConversationID.String(),
		SenderID:         row.SenderID.String(),
		SenderUsername:   row.SenderUsername,
		SenderDisplay:    row.SenderDisplayName,
		SenderAvatarURL:  row.SenderAvatarUrl,
		SequenceNumber:   row.SequenceNumber,
		MessageType:      row.MessageType,
		Body:             row.Body,
		ReplyToMessageID: uuidPtr(row.ReplyToMessageID),
		EncryptionMode:   row.EncryptionMode,
		E2EEEpoch:        int8Ptr(row.E2eeEpoch),
		SenderDeviceID:   uuidPtr(row.SenderDeviceID),
		CreatedAt:        row.CreatedAt.Time.UTC().Format(time.RFC3339),
		EditedAt:         tsPtr(row.EditedAt),
		DeletedAt:        tsPtr(row.DeletedAt),
	}
}

func dbMessageToResponse(m db.Message, sender auth.SessionUser) messageResponse {
	return messageResponse{
		ID:               m.ID.String(),
		ConversationID:   m.ConversationID.String(),
		SenderID:         m.SenderID.String(),
		SenderUsername:   sender.Username,
		SenderDisplay:    sender.DisplayName,
		SenderAvatarURL:  sender.AvatarURL,
		SequenceNumber:   m.SequenceNumber,
		MessageType:      m.MessageType,
		Body:             m.Body,
		ReplyToMessageID: uuidPtr(m.ReplyToMessageID),
		EncryptionMode:   m.EncryptionMode,
		E2EEEpoch:        int8Ptr(m.E2eeEpoch),
		SenderDeviceID:   uuidPtr(m.SenderDeviceID),
		CreatedAt:        m.CreatedAt.Time.UTC().Format(time.RFC3339),
		EditedAt:         tsPtr(m.EditedAt),
		DeletedAt:        tsPtr(m.DeletedAt),
	}
}

func uuidPtr(u pgtype.UUID) *string {
	if !u.Valid {
		return nil
	}
	s := u.String()
	return &s
}

func int8Ptr(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Int64
	return &x
}

func tsPtr(t pgtype.Timestamptz) *string {
	if !t.Valid {
		return nil
	}
	s := t.Time.UTC().Format(time.RFC3339)
	return &s
}

func parseUUID(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	err := id.Scan(strings.TrimSpace(raw))
	return id, err
}
