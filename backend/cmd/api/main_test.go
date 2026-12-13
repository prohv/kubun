package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kubun/kubun/backend/internal/auth"
	"github.com/kubun/kubun/backend/internal/platform/db"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type errSessionStore struct{}

func (errSessionStore) GetActiveSessionWithUser(context.Context, string) (db.GetActiveSessionWithUserRow, error) {
	return db.GetActiveSessionWithUserRow{}, errors.New("not found")
}

func TestHealthAndReadyEndpoints(t *testing.T) {
	t.Run("healthz always returns ok", func(t *testing.T) {
		router := newRouter(routerDeps{
			log:            zap.NewNop(),
			appEnv:         "test",
			frontendOrigin: "http://localhost:5173",
			readyCheck:     func(context.Context) error { return errors.New("db down") },
		})
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"status":"ok"}`, rec.Body.String())
	})

	t.Run("readyz returns 200 when check passes", func(t *testing.T) {
		router := newRouter(routerDeps{
			log:            zap.NewNop(),
			appEnv:         "test",
			frontendOrigin: "http://localhost:5173",
			readyCheck:     func(context.Context) error { return nil },
		})
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"status":"ready"}`, rec.Body.String())
	})

	t.Run("readyz returns 503 when check fails", func(t *testing.T) {
		router := newRouter(routerDeps{
			log:            zap.NewNop(),
			appEnv:         "test",
			frontendOrigin: "http://localhost:5173",
			readyCheck:     func(context.Context) error { return errors.New("connection refused") },
		})
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.JSONEq(t, `{"status":"unavailable"}`, rec.Body.String())
	})

	t.Run("unauthenticated /api/v1/auth/session returns 401", func(t *testing.T) {
		router := newRouter(routerDeps{
			log:            zap.NewNop(),
			appEnv:         "test",
			frontendOrigin: "http://localhost:5173",
			sessionStore:   errSessionStore{},
			authHandler:    auth.NewHandler(nil, nil, zap.NewNop(), "s", "http://localhost:5173", false),
		})
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}
