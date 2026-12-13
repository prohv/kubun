package categories

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/kubun/kubun/backend/internal/platform/httpx"
	"go.uber.org/zap"
)

var (
	hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	tokenRe    = regexp.MustCompile(`^[a-z0-9_-]+$`)
)

// Store defines the persistence operations required by the categories handler.
type Store interface {
	ListCategoriesForUser(ctx context.Context, ownerID pgtype.UUID) ([]db.Category, error)
	CreateCategory(ctx context.Context, arg db.CreateCategoryParams) (db.Category, error)
	UpdateCategory(ctx context.Context, arg db.UpdateCategoryParams) (db.Category, error)
	DeleteCategory(ctx context.Context, arg db.DeleteCategoryParams) (int64, error)
	AssignConversationCategory(ctx context.Context, arg db.AssignConversationCategoryParams) (db.ConversationCategory, error)
	ClearConversationCategory(ctx context.Context, arg db.ClearConversationCategoryParams) (int64, error)
}

// Handler serves category CRUD and conversation category assignment endpoints.
type Handler struct {
	store Store
	log   *zap.Logger
}

// NewHandler creates a categories Handler.
func NewHandler(store Store, log *zap.Logger) *Handler {
	return &Handler{store: store, log: log}
}

type categoryResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Icon      string `json:"icon"`
	IsDefault bool   `json:"is_default"`
}

func toCategoryResponse(c db.Category) categoryResponse {
	return categoryResponse{
		ID:        c.ID.String(),
		Name:      c.Name,
		Color:     c.Color,
		Icon:      c.Icon,
		IsDefault: c.IsDefault,
	}
}

type upsertCategoryRequest struct {
	Name  string `json:"name" validate:"required"`
	Color string `json:"color"`
	Icon  string `json:"icon"`
}

type assignCategoryRequest struct {
	CategoryID string `json:"category_id" validate:"required,uuid"`
}

func validateCategoryInput(req upsertCategoryRequest) (name, color, icon string, errMsg string) {
	name = strings.TrimSpace(req.Name)
	nLen := utf8.RuneCountInString(name)
	if nLen < 1 || nLen > 32 {
		return "", "", "", "name must be between 1 and 32 characters"
	}
	color = strings.TrimSpace(req.Color)
	if color != "" && (len(color) > 16 || (!hexColorRe.MatchString(color) && !tokenRe.MatchString(color))) {
		return "", "", "", "color must be a hex color or lowercase token"
	}
	icon = strings.TrimSpace(req.Icon)
	if icon != "" && (len(icon) > 32 || !tokenRe.MatchString(icon)) {
		return "", "", "", "icon must be a lowercase token (max 32 chars)"
	}
	return name, color, icon, ""
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// List returns system defaults and the authenticated user's custom categories.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	rows, err := h.store.ListCategoriesForUser(r.Context(), u.UserID)
	if err != nil {
		h.log.Error("failed to list categories", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to list categories")
		return
	}

	out := make([]categoryResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, toCategoryResponse(row))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"categories": out})
}

// Create creates a custom category owned by the authenticated user.
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var req upsertCategoryRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		return
	}
	name, color, icon, errMsg := validateCategoryInput(req)
	if errMsg != "" {
		httpx.WriteError(w, http.StatusBadRequest, errMsg)
		return
	}

	cat, err := h.store.CreateCategory(r.Context(), db.CreateCategoryParams{
		OwnerID: u.UserID,
		Name:    name,
		Color:   color,
		Icon:    icon,
	})
	if err != nil {
		if isUniqueViolation(err) {
			httpx.WriteError(w, http.StatusConflict, "category name already exists")
			return
		}
		h.log.Error("failed to create category", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to create category")
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"category": toCategoryResponse(cat)})
}

// Update renames or restyles a user-owned custom category.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var catID pgtype.UUID
	if err := catID.Scan(chi.URLParam(r, "id")); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid category id")
		return
	}

	var req upsertCategoryRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		return
	}
	name, color, icon, errMsg := validateCategoryInput(req)
	if errMsg != "" {
		httpx.WriteError(w, http.StatusBadRequest, errMsg)
		return
	}

	cat, err := h.store.UpdateCategory(r.Context(), db.UpdateCategoryParams{
		ID:      catID,
		OwnerID: u.UserID,
		Name:    name,
		Color:   color,
		Icon:    icon,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "category not found")
			return
		}
		if isUniqueViolation(err) {
			httpx.WriteError(w, http.StatusConflict, "category name already exists")
			return
		}
		h.log.Error("failed to update category", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to update category")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{"category": toCategoryResponse(cat)})
}

// Delete removes a user-owned custom category.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var catID pgtype.UUID
	if err := catID.Scan(chi.URLParam(r, "id")); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid category id")
		return
	}

	rows, err := h.store.DeleteCategory(r.Context(), db.DeleteCategoryParams{
		ID:      catID,
		OwnerID: u.UserID,
	})
	if err != nil {
		h.log.Error("failed to delete category", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to delete category")
		return
	}
	if rows == 0 {
		httpx.WriteError(w, http.StatusNotFound, "category not found")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// Assign assigns a category to a conversation for the authenticated member.
func (h *Handler) Assign(w http.ResponseWriter, r *http.Request) {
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

	var req assignCategoryRequest
	if err := httpx.DecodeAndValidate(w, r, &req); err != nil {
		return
	}

	var catID pgtype.UUID
	if err := catID.Scan(req.CategoryID); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid category id")
		return
	}

	assignment, err := h.store.AssignConversationCategory(r.Context(), db.AssignConversationCategoryParams{
		ConversationID: convID,
		UserID:         u.UserID,
		CategoryID:     catID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, http.StatusNotFound, "conversation or category not found")
			return
		}
		h.log.Error("failed to assign category", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to assign category")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"conversation_id": assignment.ConversationID.String(),
		"category_id":     assignment.CategoryID.String(),
	})
}

// Clear removes the authenticated user's category assignment for a conversation.
func (h *Handler) Clear(w http.ResponseWriter, r *http.Request) {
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

	if _, err := h.store.ClearConversationCategory(r.Context(), db.ClearConversationCategoryParams{
		ConversationID: convID,
		UserID:         u.UserID,
	}); err != nil {
		h.log.Error("failed to clear category", zap.Error(err))
		httpx.WriteError(w, http.StatusInternalServerError, "failed to clear category")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}
