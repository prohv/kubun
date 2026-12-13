package categories

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeStore struct {
	listFn   func(context.Context, pgtype.UUID) ([]db.Category, error)
	createFn func(context.Context, db.CreateCategoryParams) (db.Category, error)
	updateFn func(context.Context, db.UpdateCategoryParams) (db.Category, error)
	deleteFn func(context.Context, db.DeleteCategoryParams) (int64, error)
	assignFn func(context.Context, db.AssignConversationCategoryParams) (db.ConversationCategory, error)
	clearFn  func(context.Context, db.ClearConversationCategoryParams) (int64, error)
}

func (f *fakeStore) ListCategoriesForUser(ctx context.Context, ownerID pgtype.UUID) ([]db.Category, error) {
	return f.listFn(ctx, ownerID)
}
func (f *fakeStore) CreateCategory(ctx context.Context, arg db.CreateCategoryParams) (db.Category, error) {
	return f.createFn(ctx, arg)
}
func (f *fakeStore) UpdateCategory(ctx context.Context, arg db.UpdateCategoryParams) (db.Category, error) {
	return f.updateFn(ctx, arg)
}
func (f *fakeStore) DeleteCategory(ctx context.Context, arg db.DeleteCategoryParams) (int64, error) {
	return f.deleteFn(ctx, arg)
}
func (f *fakeStore) AssignConversationCategory(ctx context.Context, arg db.AssignConversationCategoryParams) (db.ConversationCategory, error) {
	return f.assignFn(ctx, arg)
}
func (f *fakeStore) ClearConversationCategory(ctx context.Context, arg db.ClearConversationCategoryParams) (int64, error) {
	return f.clearFn(ctx, arg)
}

func mustUUID(s string) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(s)
	return id
}

func withAuthUser(r *http.Request, userID string) *http.Request {
	return r.WithContext(auth.ContextWithUser(r.Context(), auth.SessionUser{
		UserID:   mustUUID(userID),
		Username: "alice",
	}))
}

func TestCreateCategoryValidationAndConflict(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	h := NewHandler(&fakeStore{
		createFn: func(_ context.Context, arg db.CreateCategoryParams) (db.Category, error) {
			return db.Category{}, &pgconn.PgError{Code: "23505"}
		},
	}, zap.NewNop())

	// Rejects unsafe color injection
	req := httptest.NewRequest(http.MethodPost, "/api/v1/categories", bytes.NewBufferString(`{"name":"Projects","color":"red;script"}`))
	req = withAuthUser(req, userID)
	rec := httptest.NewRecorder()
	h.Create(rec, req)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// Returns 409 on duplicate category name
	req = httptest.NewRequest(http.MethodPost, "/api/v1/categories", bytes.NewBufferString(`{"name":"Work","color":"#3b82f6"}`))
	req = withAuthUser(req, userID)
	rec = httptest.NewRecorder()
	h.Create(rec, req)
	assert.Equal(t, http.StatusConflict, rec.Code)
}

func TestUpdateAndDeleteDefaultCategoryBlocked(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	catID := "22222222-2222-2222-2222-222222222222"
	h := NewHandler(&fakeStore{
		updateFn: func(_ context.Context, arg db.UpdateCategoryParams) (db.Category, error) {
			return db.Category{}, pgx.ErrNoRows
		},
		deleteFn: func(_ context.Context, arg db.DeleteCategoryParams) (int64, error) {
			return 0, nil
		},
	}, zap.NewNop())

	r := chi.NewRouter()
	r.Patch("/categories/{id}", h.Update)
	r.Delete("/categories/{id}", h.Delete)

	req := httptest.NewRequest(http.MethodPatch, "/categories/"+catID, bytes.NewBufferString(`{"name":"Hack"}`))
	req = withAuthUser(req, userID)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	req = httptest.NewRequest(http.MethodDelete, "/categories/"+catID, nil)
	req = withAuthUser(req, userID)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestAssignConversationCategory(t *testing.T) {
	userID := "11111111-1111-1111-1111-111111111111"
	convID := "33333333-3333-3333-3333-333333333333"
	catID := "22222222-2222-2222-2222-222222222222"

	h := NewHandler(&fakeStore{
		assignFn: func(_ context.Context, arg db.AssignConversationCategoryParams) (db.ConversationCategory, error) {
			return db.ConversationCategory{
				ConversationID: arg.ConversationID,
				UserID:         arg.UserID,
				CategoryID:     arg.CategoryID,
			}, nil
		},
	}, zap.NewNop())

	r := chi.NewRouter()
	r.Put("/conversations/{id}/category", h.Assign)

	req := httptest.NewRequest(http.MethodPut, "/conversations/"+convID+"/category", bytes.NewBufferString(`{"category_id":"`+catID+`"}`))
	req = withAuthUser(req, userID)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, convID, body["conversation_id"])
	assert.Equal(t, catID, body["category_id"])
}
