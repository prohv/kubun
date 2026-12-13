package intelligence

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/ai"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

// Waker immediately notifies the in-process AI worker when a manual refresh is queued.
type Waker interface {
	Wake()
}

// Handler serves global intelligence, contextual intelligence, manual refresh, and usage endpoints.
type Handler struct {
	store Store
	waker Waker
	log   *zap.Logger
}

// NewHandler constructs an intelligence Handler. waker may be nil.
func NewHandler(store Store, waker Waker, log *zap.Logger) *Handler {
	return &Handler{store: store, waker: waker, log: log}
}

type snapshotResponse struct {
	ID                  string                  `json:"id"`
	Version             int32                   `json:"version"`
	SourceSequenceStart int64                   `json:"source_sequence_start"`
	SourceSequenceEnd   int64                   `json:"source_sequence_end"`
	GeneratedAt         string                  `json:"generated_at"`
	Payload             *ai.IntelligencePayload `json:"payload"`
}

type conversationIntelligenceResponse struct {
	ConversationID       string            `json:"conversation_id"`
	ConversationType     string            `json:"conversation_type"`
	ConversationName     string            `json:"conversation_name"`
	AIEnabled            bool              `json:"ai_enabled"`
	EncryptionMode       string            `json:"encryption_mode"`
	CategoryID           *string           `json:"category_id,omitempty"`
	CategoryName         string            `json:"category_name,omitempty"`
	LatestSequence       int64             `json:"latest_sequence"`
	LastProcessedSeq     int64             `json:"last_processed_sequence"`
	PendingMessagesCount int64             `json:"pending_messages_count"`
	IsStale              bool              `json:"is_stale"`
	ProcessingStatus     string            `json:"processing_status"`
	LastSuccessfulAt     *string           `json:"last_successful_at,omitempty"`
	Snapshot             *snapshotResponse `json:"snapshot"`
}

func decodeSnapshot(id pgtype.UUID, raw []byte, version pgtype.Int4, seqStart, seqEnd pgtype.Int8, generatedAt pgtype.Timestamptz) *snapshotResponse {
	if !id.Valid || len(raw) == 0 {
		return nil
	}
	var payload ai.IntelligencePayload
	if json.Unmarshal(raw, &payload) != nil {
		return nil
	}
	return &snapshotResponse{
		ID:                  id.String(),
		Version:             version.Int32,
		SourceSequenceStart: seqStart.Int64,
		SourceSequenceEnd:   seqEnd.Int64,
		GeneratedAt:         generatedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
		Payload:             &payload,
	}
}

func toConversationResponse(row db.GetConversationIntelligenceRow) conversationIntelligenceResponse {
	var catID *string
	if row.CategoryID.Valid {
		s := row.CategoryID.String()
		catID = &s
	}
	var lastOK *string
	if row.LastSuccessfulAt.Valid {
		s := row.LastSuccessfulAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
		lastOK = &s
	}

	snap := decodeSnapshot(
		row.SnapshotID,
		row.StructuredPayload,
		row.SnapshotVersion,
		row.SourceSequenceStart,
		row.SourceSequenceEnd,
		row.GeneratedAt,
	)

	var seqEnd int64
	if row.SourceSequenceEnd.Valid {
		seqEnd = row.SourceSequenceEnd.Int64
	}
	pendingCount := max(row.LatestSequence-seqEnd, 0)
	isStale := row.LatestSequence > seqEnd && row.LatestSequence > 0

	return conversationIntelligenceResponse{
		ConversationID:       row.ConversationID.String(),
		ConversationType:     row.ConversationType,
		ConversationName:     row.ConversationName,
		AIEnabled:            row.AiEnabled,
		EncryptionMode:       row.EncryptionMode,
		CategoryID:           catID,
		CategoryName:         row.CategoryName,
		LatestSequence:       row.LatestSequence,
		LastProcessedSeq:     row.LastProcessedSequence,
		PendingMessagesCount: pendingCount,
		IsStale:              isStale,
		ProcessingStatus:     row.JobStatus,
		LastSuccessfulAt:     lastOK,
		Snapshot:             snap,
	}
}

// GetGlobal returns latest intelligence snapshots across all active AI-enabled conversations.
func (h *Handler) GetGlobal(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var catID pgtype.UUID
	if rawCat := strings.TrimSpace(r.URL.Query().Get("category_id")); rawCat != "" {
		if err := catID.Scan(rawCat); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid category_id")
			return
		}
	}

	limit := int32(50)
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 100 {
			httpx.WriteError(w, http.StatusBadRequest, "limit must be between 1 and 100")
			return
		}
		limit = int32(parsed)
	}

	rows, err := h.store.ListGlobal(r.Context(), u.UserID, catID, limit)
	if err != nil {
		h.log.Error("failed to list global intelligence", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load global intelligence")
		return
	}

	out := make([]conversationIntelligenceResponse, 0, len(rows))
	for _, row := range rows {
		var cID *string
		if row.CategoryID.Valid {
			s := row.CategoryID.String()
			cID = &s
		}
		var lastOK *string
		if row.LastSuccessfulAt.Valid {
			s := row.LastSuccessfulAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
			lastOK = &s
		}
		snap := decodeSnapshot(
			pgtype.UUID{Bytes: row.SnapshotID.Bytes, Valid: row.SnapshotID.Valid},
			row.StructuredPayload,
			pgtype.Int4{Int32: row.SnapshotVersion, Valid: true},
			pgtype.Int8{Int64: row.SourceSequenceStart, Valid: true},
			pgtype.Int8{Int64: row.SourceSequenceEnd, Valid: true},
			row.GeneratedAt,
		)
		pendingCount := max(row.LatestSequence-row.SourceSequenceEnd, 0)
		out = append(out, conversationIntelligenceResponse{
			ConversationID:       row.ConversationID.String(),
			ConversationType:     row.ConversationType,
			ConversationName:     row.ConversationName,
			AIEnabled:            row.AiEnabled,
			CategoryID:           cID,
			CategoryName:         row.CategoryName,
			LatestSequence:       row.LatestSequence,
			PendingMessagesCount: pendingCount,
			IsStale:              row.LatestSequence > row.SourceSequenceEnd,
			ProcessingStatus:     row.JobStatus,
			LastSuccessfulAt:     lastOK,
			Snapshot:             snap,
		})
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

// GetConversation returns the latest intelligence snapshot and staleness metadata for one chat.
func (h *Handler) GetConversation(w http.ResponseWriter, r *http.Request) {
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

	row, err := h.store.GetConversation(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		h.log.Error("failed to get conversation intelligence", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load intelligence")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"intelligence": toConversationResponse(row)})
}

// Refresh triggers an immediate intelligence update subject to consent and 10/24h quota.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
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

	res, err := h.store.RequestManualRefresh(r.Context(), convID, u.UserID)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
		case errors.Is(err, ErrAIDisabled), errors.Is(err, ErrConsentRequired):
			httpx.WriteError(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrQuotaExceeded):
			httpx.WriteError(w, http.StatusTooManyRequests, err.Error())
		default:
			h.log.Error("failed to refresh intelligence", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to refresh intelligence")
		}
		return
	}

	if !res.Queued {
		var item *conversationIntelligenceResponse
		if res.Snapshot != nil {
			mapped := toConversationResponse(*res.Snapshot)
			item = &mapped
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"status":          "fresh",
			"quota_used":      res.QuotaUsed,
			"quota_limit":     ManualRefreshLimit24h,
			"quota_remaining": max(ManualRefreshLimit24h-res.QuotaUsed, 0),
			"intelligence":    item,
		})
		return
	}

	if h.waker != nil {
		h.waker.Wake()
	}

	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{
		"status":          "queued",
		"quota_used":      res.QuotaUsed,
		"quota_limit":     ManualRefreshLimit24h,
		"quota_remaining": max(ManualRefreshLimit24h-res.QuotaUsed, 0),
	})
}

// GetUsage returns the user's 24h manual refresh quota and token usage summary.
func (h *Handler) GetUsage(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	summary, err := h.store.GetUsageSummary(r.Context(), u.UserID)
	if err != nil {
		h.log.Error("failed to get AI usage summary", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load usage")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"manual_refresh_used":      summary.ManualRefreshUsed,
		"manual_refresh_limit":     ManualRefreshLimit24h,
		"manual_refresh_remaining": max(ManualRefreshLimit24h-summary.ManualRefreshUsed, 0),
		"total_tokens_24h":         summary.TotalTokens24h,
	})
}
