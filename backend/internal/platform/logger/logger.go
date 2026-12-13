package logger

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const slowRequestThreshold = 200 * time.Millisecond

// New builds a Zap logger configured without sampling so exact error counts are preserved.
func New(appEnv, level string) (*zap.Logger, error) {
	isProd := strings.EqualFold(appEnv, "production")

	lvl, err := parseLevel(level, isProd)
	if err != nil {
		return nil, err
	}

	encoderCfg := zap.NewProductionEncoderConfig()
	encoderCfg.TimeKey = "ts"
	encoderCfg.EncodeTime = zapcore.ISO8601TimeEncoder

	encoding := "console"
	if isProd {
		encoding = "json"
	} else {
		encoderCfg.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}

	cfg := zap.Config{
		Level:            zap.NewAtomicLevelAt(lvl),
		Development:      !isProd,
		Sampling:         nil, // Never drop repeated events or error counts.
		Encoding:         encoding,
		EncoderConfig:    encoderCfg,
		OutputPaths:      []string{"stdout"},
		ErrorOutputPaths: []string{"stderr"},
	}

	log, err := cfg.Build()
	if err != nil {
		return nil, fmt.Errorf("build zap logger: %w", err)
	}
	return log, nil
}

func parseLevel(level string, isProd bool) (zapcore.Level, error) {
	if strings.TrimSpace(level) == "" {
		if isProd {
			return zapcore.WarnLevel, nil
		}
		return zapcore.InfoLevel, nil
	}
	var lvl zapcore.Level
	if err := lvl.UnmarshalText([]byte(strings.ToLower(strings.TrimSpace(level)))); err != nil {
		return zapcore.InfoLevel, fmt.Errorf("invalid LOG_LEVEL %q: %w", level, err)
	}
	return lvl, nil
}

// HTTPMiddleware logs HTTP requests with minimal noise:
//   - Skips /healthz and /readyz unless status >= 500.
//   - In production, logs only 4xx/5xx or slow (>200ms) requests unless Info logging is explicitly enabled.
//   - Never logs headers, cookies, tokens, or request bodies.
func HTTPMiddleware(log *zap.Logger, appEnv string) func(http.Handler) http.Handler {
	return httpMiddlewareWithClock(log, appEnv, time.Since)
}

func httpMiddlewareWithClock(log *zap.Logger, appEnv string, since func(time.Time) time.Duration) func(http.Handler) http.Handler {
	isProd := strings.EqualFold(appEnv, "production")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			duration := since(start)

			if (r.URL.Path == "/healthz" || r.URL.Path == "/readyz") && status < http.StatusInternalServerError {
				return
			}

			isSlow := duration > slowRequestThreshold
			isErr := status >= http.StatusBadRequest
			infoEnabled := log.Core().Enabled(zapcore.InfoLevel)

			if isProd && !isErr && !isSlow && !infoEnabled {
				return
			}

			fields := []zap.Field{
				zap.String("request_id", middleware.GetReqID(r.Context())),
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.Int("status", status),
				zap.Int64("duration_ms", duration.Milliseconds()),
				zap.Int("bytes", ww.BytesWritten()),
			}

			switch {
			case status >= http.StatusInternalServerError:
				log.Error("http request", fields...)
			case status >= http.StatusBadRequest || isSlow:
				log.Warn("http request", fields...)
			default:
				log.Info("http request", fields...)
			}
		})
	}
}
