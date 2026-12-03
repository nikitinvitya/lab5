package config

import (
	"os"
	"time"
)

type Config struct {
	Port            string
	DatabaseURL     string
	JWTSecret       string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	AppRevision     string
}

func Load() *Config {
	return &Config{
		Port:            getenv("PORT", "8080"),
		DatabaseURL:     getenv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/test_lab5db?sslmode=disable"),
		JWTSecret:       getenv("JWT_SECRET", "test-lab5-secret-key"),
		AccessTokenTTL:  getDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL: getDuration("REFRESH_TOKEN_TTL", 7*24*time.Hour),
		AppRevision:     revision(),
	}
}

// revision reports the Git commit deployed in this process.
// APP_REVISION is set by CI/staging, RENDER_GIT_COMMIT is injected by Render,
// so production reports the exact SHA promoted by the deploy workflow.
func revision() string {
	if value := os.Getenv("APP_REVISION"); value != "" {
		return value
	}
	return os.Getenv("RENDER_GIT_COMMIT")
}

func getenv(key, def string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return def
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return def
	}
	return parsed
}
