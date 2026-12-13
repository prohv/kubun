package invitations

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

var (
	ErrInviteNotFound = errors.New("invitation not found")
	ErrInviteInvalid  = errors.New("invitation expired, revoked, or exhausted")
)

// Store abstracts invitation persistence for testing.
type Store interface {
	GetConversationForMember(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetConversationForMemberRow, error)
	CreateInvitation(ctx context.Context, arg db.CreateInvitationParams) (db.CreateInvitationRow, error)
	ListActiveInvitations(ctx context.Context, conversationID pgtype.UUID) ([]db.ListActiveInvitationsRow, error)
	RevokeInvitation(ctx context.Context, invitationID, actorUserID pgtype.UUID) error
	JoinByTokenHash(ctx context.Context, tokenHash string, userID pgtype.UUID) (conversationID pgtype.UUID, alreadyMember bool, err error)
}

// PGStore implements Store using pgxpool and sqlc.
type PGStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

// NewPGStore constructs a PostgreSQL-backed invitation Store.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool, queries: db.New(pool)}
}

func (s *PGStore) GetConversationForMember(ctx context.Context, conversationID, userID pgtype.UUID) (db.GetConversationForMemberRow, error) {
	return s.queries.GetConversationForMember(ctx, db.GetConversationForMemberParams{
		ID:     conversationID,
		UserID: userID,
	})
}

func (s *PGStore) CreateInvitation(ctx context.Context, arg db.CreateInvitationParams) (db.CreateInvitationRow, error) {
	return s.queries.CreateInvitation(ctx, arg)
}

func (s *PGStore) ListActiveInvitations(ctx context.Context, conversationID pgtype.UUID) ([]db.ListActiveInvitationsRow, error) {
	return s.queries.ListActiveInvitations(ctx, conversationID)
}

func (s *PGStore) RevokeInvitation(ctx context.Context, invitationID, actorUserID pgtype.UUID) error {
	_, err := s.queries.RevokeInvitation(ctx, db.RevokeInvitationParams{
		ID:     invitationID,
		UserID: actorUserID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInviteNotFound
	}
	return err
}

func (s *PGStore) JoinByTokenHash(ctx context.Context, tokenHash string, userID pgtype.UUID) (pgtype.UUID, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgtype.UUID{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := s.queries.WithTx(tx)

	meta, err := q.GetInvitationConversationByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, false, ErrInviteNotFound
		}
		return pgtype.UUID{}, false, err
	}

	if _, err := q.GetActiveMember(ctx, db.GetActiveMemberParams{
		ConversationID: meta.ConversationID,
		UserID:         userID,
	}); err == nil {
		if err := tx.Commit(ctx); err != nil {
			return pgtype.UUID{}, false, err
		}
		return meta.ConversationID, true, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, false, err
	}

	convID, err := q.ClaimInvitationByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, false, ErrInviteInvalid
		}
		return pgtype.UUID{}, false, err
	}

	if err := q.AddConversationMember(ctx, db.AddConversationMemberParams{
		ConversationID: convID,
		UserID:         userID,
		Role:           "member",
		ConsentStatus:  "pending",
	}); err != nil {
		return pgtype.UUID{}, false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return pgtype.UUID{}, false, err
	}
	return convID, false, nil
}

// Handler serves group invitation endpoints.
type Handler struct {
	store Store
	log   *zap.Logger
}

// NewHandler creates an invitations Handler.
func NewHandler(store Store, log *zap.Logger) *Handler {
	return &Handler{store: store, log: log}
}

type createInvitationRequest struct {
	ExpiresInHours int  `json:"expires_in_hours" validate:"omitempty,min=1,max=720"`
	MaxUses        *int `json:"max_uses" validate:"omitempty,min=1,max=1000"`
}

type invitationResponse struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversation_id"`
	ExpiresAt      string `json:"expires_at"`
	MaxUses        *int32 `json:"max_uses,omitempty"`
	UseCount       int32  `json:"use_count"`
	Token          string `json:"token,omitempty"`
}

// Create generates a CSPRNG group invitation link (owner/admin only).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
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
		httpx.WriteError(w, http.StatusBadRequest, "invitations only apply to group conversations")
		return
	}
	if conv.MyRole != "owner" && conv.MyRole != "admin" {
		httpx.WriteError(w, http.StatusForbidden, "admin or owner role required")
		return
	}

	var req createInvitationRequest
	if r.ContentLength > 0 {
		if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	hours := req.ExpiresInHours
	if hours == 0 {
		hours = 72
	}
	expiresAt := time.Now().UTC().Add(time.Duration(hours) * time.Hour)

	var maxUses pgtype.Int4
	if req.MaxUses != nil {
		maxUses = pgtype.Int4{Int32: int32(*req.MaxUses), Valid: true}
	}

	rawToken, tokenHash, err := auth.GenerateToken()
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "failed to generate invitation")
		return
	}

	row, err := h.store.CreateInvitation(r.Context(), db.CreateInvitationParams{
		ConversationID: convID,
		TokenHash:      tokenHash,
		CreatedBy:      u.UserID,
		ExpiresAt:      pgtype.Timestamptz{Time: expiresAt, Valid: true},
		MaxUses:        maxUses,
	})
	if err != nil {
		h.log.Error("failed to create invitation", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to create invitation")
		return
	}

	var outMax *int32
	if row.MaxUses.Valid {
		v := row.MaxUses.Int32
		outMax = &v
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"invitation": invitationResponse{
			ID:             row.ID.String(),
			ConversationID: row.ConversationID.String(),
			ExpiresAt:      row.ExpiresAt.Time.UTC().Format(time.RFC3339),
			MaxUses:        outMax,
			UseCount:       row.UseCount,
			Token:          rawToken,
		},
	})
}

// List returns active invitations for a group (owner/admin only, never exposes hashes).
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

	conv, err := h.store.GetConversationForMember(r.Context(), convID, u.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation not found")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "failed to load conversation")
		return
	}

	if conv.MyRole != "owner" && conv.MyRole != "admin" {
		httpx.WriteError(w, http.StatusForbidden, "admin or owner role required")
		return
	}

	rows, err := h.store.ListActiveInvitations(r.Context(), convID)
	if err != nil {
		h.log.Error("failed to list invitations", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to list invitations")
		return
	}

	out := make([]invitationResponse, 0, len(rows))
	for _, row := range rows {
		var outMax *int32
		if row.MaxUses.Valid {
			v := row.MaxUses.Int32
			outMax = &v
		}
		out = append(out, invitationResponse{
			ID:             row.ID.String(),
			ConversationID: row.ConversationID.String(),
			ExpiresAt:      row.ExpiresAt.Time.UTC().Format(time.RFC3339),
			MaxUses:        outMax,
			UseCount:       row.UseCount,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"invitations": out})
}

// Revoke disables an invitation if the caller is owner/admin of its group.
func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	invID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid invitation id")
		return
	}

	if err := h.store.RevokeInvitation(r.Context(), invID, u.UserID); err != nil {
		if errors.Is(err, ErrInviteNotFound) {
			httpx.WriteError(w, http.StatusNotFound, "invitation not found")
			return
		}
		h.log.Error("failed to revoke invitation", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to revoke invitation")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

type joinInvitationRequest struct {
	Token string `json:"token" validate:"required,min=16,max=256"`
}

// Join adds the authenticated onboarded user to a group using a valid invite token.
func (h *Handler) Join(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req joinInvitationRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	convID, alreadyMember, err := h.store.JoinByTokenHash(r.Context(), auth.HashToken(strings.TrimSpace(req.Token)), u.UserID)
	if err != nil {
		switch {
		case errors.Is(err, ErrInviteNotFound):
			httpx.WriteError(w, http.StatusNotFound, "invalid invitation token")
		case errors.Is(err, ErrInviteInvalid):
			httpx.WriteError(w, http.StatusGone, "invitation is expired, revoked, or has reached its usage limit")
		default:
			h.log.Error("failed to join via invitation", zap.Error(err))
			httpx.WriteError(w, http.StatusInternalServerError, "failed to join group")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"conversation_id": convID.String(),
		"already_member":  alreadyMember,
	})
}

func parseUUID(raw string) (pgtype.UUID, error) {
	var id pgtype.UUID
	err := id.Scan(strings.TrimSpace(raw))
	return id, err
}
