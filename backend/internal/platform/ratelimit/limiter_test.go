package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLimiter(t *testing.T) {
	lim := New(2, time.Minute)
	now := time.Now()
	lim.now = func() time.Time { return now }

	handler := lim.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "1.2.3.4:1234"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusTooManyRequests, rec.Code)

	// Window reset allows requests again.
	now = now.Add(61 * time.Second)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req)
	require.Equal(t, http.StatusOK, rec2.Code)
}

func TestClientIPWithProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.1:4321"
	req.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.5")

	// 0 trusted hops ignores spoofable X-Forwarded-For.
	require.Equal(t, "10.0.0.1", ClientIPWithProxy(req, 0))
	// 1 trusted hop picks rightmost proxy-appended client IP.
	require.Equal(t, "203.0.113.5", ClientIPWithProxy(req, 1))
	// Spoofed/invalid entry falls back to RemoteAddr.
	req.Header.Set("X-Forwarded-For", "not-an-ip")
	require.Equal(t, "10.0.0.1", ClientIPWithProxy(req, 1))
}

func TestHybridMiddleware(t *testing.T) {
	userLim := New(2, time.Minute)
	ipLim := New(10, time.Minute)
	h := HybridMiddleware(
		userLim,
		ipLim,
		func(r *http.Request) string { return r.Header.Get("X-User-ID") },
		ClientIP,
	)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// User A hits user limit after 2, while User B on same IP still succeeds.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr = "198.51.100.1:1111"
		req.Header.Set("X-User-ID", "user-a")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
	}

	reqA3 := httptest.NewRequest(http.MethodPost, "/", nil)
	reqA3.RemoteAddr = "198.51.100.1:1111"
	reqA3.Header.Set("X-User-ID", "user-a")
	recA3 := httptest.NewRecorder()
	h.ServeHTTP(recA3, reqA3)
	require.Equal(t, http.StatusTooManyRequests, recA3.Code)

	reqB := httptest.NewRequest(http.MethodPost, "/", nil)
	reqB.RemoteAddr = "198.51.100.1:1111"
	reqB.Header.Set("X-User-ID", "user-b")
	recB := httptest.NewRecorder()
	h.ServeHTTP(recB, reqB)
	require.Equal(t, http.StatusOK, recB.Code)
}
