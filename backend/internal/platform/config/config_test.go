package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigValidate(t *testing.T) {
	base := Config{
		AppEnv:         "development",
		APIPort:        8080,
		DatabaseURL:    "postgres://kubun:kubun@localhost:5432/kubun?sslmode=disable",
		FrontendOrigin: "http://localhost:5173",
	}
	require.NoError(t, base.Validate())

	t.Run("production rejects weak session secret", func(t *testing.T) {
		c := base
		c.AppEnv = "production"
		c.FrontendOrigin = "https://kubun.app"
		c.DatabaseURL = "postgres://kubun:kubun@db.neon.tech/kubun?sslmode=require"
		c.SessionSecret = "short"
		require.Error(t, c.Validate())

		c.SessionSecret = "replace-with-32-byte-random-secret"
		require.Error(t, c.Validate())
	})

	t.Run("production rejects non-https origin or sslmode=disable", func(t *testing.T) {
		c := base
		c.AppEnv = "production"
		c.SessionSecret = "0123456789abcdef0123456789abcdef"
		require.Error(t, c.Validate())

		c.FrontendOrigin = "https://kubun.app"
		require.Error(t, c.Validate())

		c.DatabaseURL = "postgres://kubun:kubun@db.neon.tech/kubun?sslmode=require"
		require.NoError(t, c.Validate())
	})
}
