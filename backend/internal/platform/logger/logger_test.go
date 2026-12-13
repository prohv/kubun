package logger

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestNewLoggerNoSampling(t *testing.T) {
	log, err := New("production", "")
	require.NoError(t, err)
	require.False(t, log.Core().Enabled(zapcore.InfoLevel))
	require.True(t, log.Core().Enabled(zapcore.WarnLevel))

	_, err = New("production", "invalid-level")
	require.Error(t, err)
}

func TestHTTPMiddleware(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	badHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})

	t.Run("skips health checks in all envs", func(t *testing.T) {
		core, logs := observer.New(zapcore.InfoLevel)
		mw := httpMiddlewareWithClock(zap.New(core), "development", func(time.Time) time.Duration {
			return 5 * time.Millisecond
		})

		for _, path := range []string{"/healthz", "/readyz"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			mw(okHandler).ServeHTTP(httptest.NewRecorder(), req)
		}
		require.Empty(t, logs.All())
	})

	t.Run("production suppresses fast 200 but logs slow 200 and 4xx", func(t *testing.T) {
		core, logs := observer.New(zapcore.WarnLevel)
		fastMW := httpMiddlewareWithClock(zap.New(core), "production", func(time.Time) time.Duration {
			return 10 * time.Millisecond
		})
		slowMW := httpMiddlewareWithClock(zap.New(core), "production", func(time.Time) time.Duration {
			return 250 * time.Millisecond
		})

		fastMW(okHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil))
		require.Empty(t, logs.All())

		slowMW(okHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/slow", nil))
		require.Equal(t, 1, logs.Len())
		require.Equal(t, zapcore.WarnLevel, logs.All()[0].Level)

		fastMW(badHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/bad", nil))
		require.Equal(t, 2, logs.Len())
	})

	t.Run("development logs normal 200 requests", func(t *testing.T) {
		core, logs := observer.New(zapcore.InfoLevel)
		mw := httpMiddlewareWithClock(zap.New(core), "development", func(time.Time) time.Duration {
			return 5 * time.Millisecond
		})

		mw(okHandler).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil))
		require.Equal(t, 1, logs.Len())
		require.Equal(t, zapcore.InfoLevel, logs.All()[0].Level)
	})
}
