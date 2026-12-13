package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// OIDCClaims holds verified identity claims from the OIDC ID token.
type OIDCClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
}

// OIDCProvider abstracts Google OIDC login & token verification for testing.
type OIDCProvider interface {
	AuthCodeURL(state, nonce string) string
	ExchangeAndVerify(ctx context.Context, code, expectedNonce string) (OIDCClaims, error)
}

// GoogleOIDCProvider implements OIDCProvider using Google OAuth 2.0 / OIDC.
type GoogleOIDCProvider struct {
	oauthCfg *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// NewGoogleOIDCProvider initializes Google OIDC discovery and token verification.
func NewGoogleOIDCProvider(ctx context.Context, clientID, clientSecret, redirectURL string) (*GoogleOIDCProvider, error) {
	if clientID == "" || clientSecret == "" {
		return nil, errors.New("google oauth client credentials not configured")
	}

	provider, err := oidc.NewProvider(ctx, "https://accounts.google.com")
	if err != nil {
		return nil, fmt.Errorf("init google oidc provider: %w", err)
	}

	oauthCfg := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		Endpoint:     google.Endpoint,
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
	}

	return &GoogleOIDCProvider{
		oauthCfg: oauthCfg,
		verifier: provider.Verifier(&oidc.Config{ClientID: clientID}),
	}, nil
}

// AuthCodeURL builds the Google authorization redirect URL with state and OIDC nonce.
func (g *GoogleOIDCProvider) AuthCodeURL(state, nonce string) string {
	return g.oauthCfg.AuthCodeURL(state, oidc.Nonce(nonce))
}

// ExchangeAndVerify exchanges the authorization code and validates the OIDC ID token signature, issuer, audience, and nonce.
func (g *GoogleOIDCProvider) ExchangeAndVerify(ctx context.Context, code, expectedNonce string) (OIDCClaims, error) {
	token, err := g.oauthCfg.Exchange(ctx, code)
	if err != nil {
		return OIDCClaims{}, fmt.Errorf("oauth code exchange: %w", err)
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return OIDCClaims{}, errors.New("missing id_token in oauth response")
	}

	idToken, err := g.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return OIDCClaims{}, fmt.Errorf("verify id_token: %w", err)
	}

	if idToken.Nonce != expectedNonce {
		return OIDCClaims{}, errors.New("oidc nonce mismatch")
	}

	var claims struct {
		Subject       string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return OIDCClaims{}, fmt.Errorf("parse id_token claims: %w", err)
	}
	if !claims.EmailVerified || claims.Email == "" || claims.Subject == "" {
		return OIDCClaims{}, errors.New("unverified or incomplete google account claims")
	}

	return OIDCClaims{
		Subject:       claims.Subject,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
		Picture:       claims.Picture,
	}, nil
}
