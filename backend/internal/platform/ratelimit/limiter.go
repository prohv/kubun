package ratelimit

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type bucket struct {
	count   int
	resetAt time.Time
}

// Limiter enforces a fixed-window per-key request limit with bounded memory.
type Limiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]bucket
	now     func() time.Time
}

// New creates a per-key rate limiter allowing `limit` requests per `window`.
func New(limit int, window time.Duration) *Limiter {
	return &Limiter{
		limit:   limit,
		window:  window,
		buckets: make(map[string]bucket),
		now:     time.Now,
	}
}

// Allow reports whether a request for `key` is within the rate limit.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if len(l.buckets) > 10_000 {
		for k, b := range l.buckets {
			if now.After(b.resetAt) {
				delete(l.buckets, k)
			}
		}
		if len(l.buckets) > 20_000 {
			clear(l.buckets)
		}
	}

	b, ok := l.buckets[key]
	if !ok || now.After(b.resetAt) {
		l.buckets[key] = bucket{count: 1, resetAt: now.Add(l.window)}
		return true, 0
	}

	if b.count >= l.limit {
		return false, b.resetAt.Sub(now)
	}

	b.count++
	l.buckets[key] = b
	return true, 0
}

// Middleware rate-limits requests by client IP.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return l.MiddlewareWithKey(ClientIP)(next)
}

// MiddlewareWithKey rate-limits requests using a caller-supplied key extractor.
func (l *Limiter) MiddlewareWithKey(keyFn func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := ""
			if keyFn != nil {
				key = keyFn(r)
			}
			if key == "" {
				key = ClientIP(r)
			}
			allowed, retryAfter := l.Allow(key)
			if !allowed {
				writeRateLimitExceeded(w, retryAfter)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// HybridMiddleware enforces a primary per-user limit (when authenticated) plus a secondary IP ceiling.
func HybridMiddleware(userLimiter, ipLimiter *Limiter, userKeyFn, ipKeyFn func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if userLimiter != nil && userKeyFn != nil {
				if userKey := userKeyFn(r); userKey != "" {
					if allowed, retryAfter := userLimiter.Allow("u:" + userKey); !allowed {
						writeRateLimitExceeded(w, retryAfter)
						return
					}
				}
			}
			if ipLimiter != nil {
				ip := ""
				if ipKeyFn != nil {
					ip = ipKeyFn(r)
				}
				if ip == "" {
					ip = ClientIP(r)
				}
				if allowed, retryAfter := ipLimiter.Allow("ip:" + ip); !allowed {
					writeRateLimitExceeded(w, retryAfter)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeRateLimitExceeded(w http.ResponseWriter, retryAfter time.Duration) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", "60")
	if retryAfter > 0 {
		secs := int(retryAfter.Seconds()) + 1
		w.Header().Set("Retry-After", itoa(secs))
	}
	w.WriteHeader(http.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": "rate limit exceeded"})
}

// ClientIP extracts the client IP from RemoteAddr without trusting X-Forwarded-For.
func ClientIP(r *http.Request) string {
	return ClientIPWithProxy(r, 0)
}

// ClientIPWithProxy extracts the client IP, honoring up to trustedHops rightmost X-Forwarded-For entries.
func ClientIPWithProxy(r *http.Request, trustedHops int) string {
	if trustedHops > 0 {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			idx := len(parts) - trustedHops
			if idx >= 0 && idx < len(parts) {
				candidate := strings.TrimSpace(parts[idx])
				if ip := net.ParseIP(candidate); ip != nil {
					return ip.String()
				}
			}
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func itoa(n int) string {
	if n <= 0 {
		return "1"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
