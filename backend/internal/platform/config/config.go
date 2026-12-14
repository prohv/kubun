package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// Config holds application configuration loaded from environment variables.
type Config struct {
	AppEnv           string `env:"APP_ENV" envDefault:"development"`
	APIPort          int    `env:"API_PORT" envDefault:"8080"`
	LogLevel         string `env:"LOG_LEVEL" envDefault:""`
	DatabaseURL      string `env:"DATABASE_URL" envDefault:"postgres://kubun:kubun_dev@localhost:5432/kubun?sslmode=disable"`
	FrontendOrigin   string `env:"FRONTEND_ORIGIN" envDefault:"http://localhost:5173"`
	SessionSecret    string `env:"SESSION_SECRET" envDefault:""`
	TrustedProxyHops int    `env:"TRUSTED_PROXY_HOPS" envDefault:"0"`

	GoogleClientID     string `env:"GOOGLE_CLIENT_ID" envDefault:""`
	GoogleClientSecret string `env:"GOOGLE_CLIENT_SECRET" envDefault:""`
	GoogleRedirectURL  string `env:"GOOGLE_REDIRECT_URL" envDefault:"http://localhost:8080/api/v1/auth/google/callback"`

	AWSEndpointURL_S3  string `env:"AWS_ENDPOINT_URL_S3" envDefault:""`
	AWSAccessKeyID     string `env:"AWS_ACCESS_KEY_ID" envDefault:""`
	AWSSecretAccessKey string `env:"AWS_SECRET_ACCESS_KEY" envDefault:""`
	AWSRegion          string `env:"AWS_REGION" envDefault:"us-east-2"`
	S3BucketName       string `env:"S3_BUCKET_NAME" envDefault:"kubun-media"`

	GeminiAPIKey  string        `env:"GEMINI_API_KEY" envDefault:""`
	GeminiModel   string        `env:"GEMINI_MODEL" envDefault:"gemini-2.5-flash"`
	GeminiTimeout time.Duration `env:"GEMINI_TIMEOUT" envDefault:"30s"`
}

// Load parses environment variables into a validated Config struct.
func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return Config{}, fmt.Errorf("parse env config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate enforces baseline safety invariants, with stricter checks in production.
func (c Config) Validate() error {
	if c.APIPort < 1 || c.APIPort > 65535 {
		return fmt.Errorf("invalid API_PORT: %d", c.APIPort)
	}
	if c.TrustedProxyHops < 0 {
		return fmt.Errorf("invalid TRUSTED_PROXY_HOPS: %d", c.TrustedProxyHops)
	}
	if strings.EqualFold(c.AppEnv, "production") {
		secret := strings.TrimSpace(c.SessionSecret)
		if len(secret) < 32 || secret == "replace-with-32-byte-random-secret" {
			return errors.New("SESSION_SECRET must be at least 32 characters in production")
		}
		if !strings.HasPrefix(strings.TrimSpace(c.FrontendOrigin), "https://") {
			return errors.New("FRONTEND_ORIGIN must use https:// in production")
		}
		if strings.Contains(strings.ToLower(c.DatabaseURL), "sslmode=disable") {
			return errors.New("DATABASE_URL must not disable SSL in production")
		}
	}
	return nil
}
