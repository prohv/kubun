package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestHealthAndReadyEndpoints(t *testing.T) {
	t.Run("healthz always returns ok", func(t *testing.T) {
		router := newRouter(zap.NewNop(), "test", func(context.Context) error {
			return errors.New("db down")
		})
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"status":"ok"}`, rec.Body.String())
	})

	t.Run("readyz returns 200 when check passes", func(t *testing.T) {
		router := newRouter(zap.NewNop(), "test", func(context.Context) error { return nil })
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.JSONEq(t, `{"status":"ready"}`, rec.Body.String())
	})

	t.Run("readyz returns 503 when check fails", func(t *testing.T) {
		router := newRouter(zap.NewNop(), "test", func(context.Context) error {
			return errors.New("connection refused")
		})
		req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.JSONEq(t, `{"status":"unavailable"}`, rec.Body.String())
	})
}
