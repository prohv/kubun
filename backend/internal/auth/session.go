package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	SessionCookieName    = "kubun_session"
	oauthStateCookieName = "kubun_oauth_state"
	SessionTTL           = 7 * 24 * time.Hour
	oauthStateTTL        = 10 * time.Minute
)

// GenerateToken returns a cryptographically random raw token and its SHA-256 hex digest.
func GenerateToken() (raw string, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate random token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashToken(raw), nil
}

// HashToken returns the SHA-256 hex digest of a raw token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// SetSessionCookie writes the HttpOnly session cookie.
func SetSessionCookie(w http.ResponseWriter, rawToken string, expiresAt time.Time, isProd bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		Secure:   isProd,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookie expires the session cookie immediately.
func ClearSessionCookie(w http.ResponseWriter, isProd bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isProd,
		SameSite: http.SameSiteLaxMode,
	})
}

// SetOAuthStateCookie stores HMAC-signed OAuth state and OIDC nonce in a short-lived HttpOnly cookie.
func SetOAuthStateCookie(w http.ResponseWriter, secret, state, nonce string, isProd bool) {
	payload := state + "." + nonce
	sig := signPayload(secret, payload)
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    payload + "." + sig,
		Path:     "/api/v1/auth",
		MaxAge:   int(oauthStateTTL.Seconds()),
		HttpOnly: true,
		Secure:   isProd,
		SameSite: http.SameSiteLaxMode,
	})
}

// VerifyOAuthStateCookie validates the signed OAuth state cookie and returns its state and nonce.
func VerifyOAuthStateCookie(w http.ResponseWriter, r *http.Request, secret string, isProd bool) (state, nonce string, err error) {
	c, err := r.Cookie(oauthStateCookieName)
	if err != nil {
		return "", "", errors.New("missing oauth state cookie")
	}
	// Always clear after reading (one-time use).
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isProd,
		SameSite: http.SameSiteLaxMode,
	})

	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		return "", "", errors.New("malformed oauth state cookie")
	}
	payload := parts[0] + "." + parts[1]
	expected := signPayload(secret, payload)
	if !hmac.Equal([]byte(parts[2]), []byte(expected)) {
		return "", "", errors.New("invalid oauth state signature")
	}
	return parts[0], parts[1], nil
}

func signPayload(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
