package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	// обнуляем переменные, чтобы тест не зависел от окружения разработчика
	for _, key := range []string{"PORT", "ACCESS_TOKEN_TTL", "REFRESH_TOKEN_TTL", "JWT_SECRET", "APP_REVISION", "RENDER_GIT_COMMIT", "PGHOST", "DATABASE_URL"} {
		t.Setenv(key, "")
	}

	cfg := Load()

	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want 8080", cfg.Port)
	}
	if cfg.AccessTokenTTL != 15*time.Minute {
		t.Errorf("AccessTokenTTL = %s, want 15m", cfg.AccessTokenTTL)
	}
	if cfg.RefreshTokenTTL != 7*24*time.Hour {
		t.Errorf("RefreshTokenTTL = %s, want 168h", cfg.RefreshTokenTTL)
	}
	if cfg.DatabaseURL == "" || cfg.JWTSecret == "" {
		t.Error("DatabaseURL and JWTSecret must not be empty")
	}
}

func TestLoadReadsEnvironment(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("ACCESS_TOKEN_TTL", "30m")
	t.Setenv("REFRESH_TOKEN_TTL", "24h")
	t.Setenv("JWT_SECRET", "environment-secret")

	cfg := Load()

	if cfg.Port != "9090" {
		t.Errorf("Port = %q, want 9090", cfg.Port)
	}
	if cfg.AccessTokenTTL != 30*time.Minute {
		t.Errorf("AccessTokenTTL = %s, want 30m", cfg.AccessTokenTTL)
	}
	if cfg.RefreshTokenTTL != 24*time.Hour {
		t.Errorf("RefreshTokenTTL = %s, want 24h", cfg.RefreshTokenTTL)
	}
	if cfg.JWTSecret != "environment-secret" {
		t.Errorf("JWTSecret = %q, want environment-secret", cfg.JWTSecret)
	}
}

func TestLoadFallsBackOnInvalidDuration(t *testing.T) {
	t.Setenv("ACCESS_TOKEN_TTL", "forever")
	t.Setenv("REFRESH_TOKEN_TTL", "-5m")

	cfg := Load()

	if cfg.AccessTokenTTL != 15*time.Minute {
		t.Errorf("AccessTokenTTL = %s, want default 15m", cfg.AccessTokenTTL)
	}
	if cfg.RefreshTokenTTL != 7*24*time.Hour {
		t.Errorf("RefreshTokenTTL = %s, want default 168h", cfg.RefreshTokenTTL)
	}
}

func TestAppRevisionPrefersExplicitValue(t *testing.T) {
	t.Setenv("APP_REVISION", "cafebabe")
	t.Setenv("RENDER_GIT_COMMIT", "0123456789abcdef")

	if got := Load().AppRevision; got != "cafebabe" {
		t.Errorf("AppRevision = %q, want cafebabe", got)
	}
}

func TestAppRevisionFallsBackToRenderCommit(t *testing.T) {
	t.Setenv("APP_REVISION", "")
	t.Setenv("RENDER_GIT_COMMIT", "0123456789abcdef")

	if got := Load().AppRevision; got != "0123456789abcdef" {
		t.Errorf("AppRevision = %q, want RENDER_GIT_COMMIT value", got)
	}
}

// TestDatabaseURLFromPGVars: на Render реквизиты приходят отдельными
// PG*-переменными, а имя логической базы (staging/production) задаётся
// своей переменной — URL собирается приложением.
func TestDatabaseURLFromPGVars(t *testing.T) {
	t.Setenv("PGHOST", "db.example.com")
	t.Setenv("PGPORT", "5432")
	t.Setenv("PGUSER", "lab5_user")
	t.Setenv("PGPASSWORD", "secret")
	t.Setenv("PGDATABASE", "lab5_staging")

	want := "postgres://lab5_user:secret@db.example.com:5432/lab5_staging?sslmode=require"
	if got := Load().DatabaseURL; got != want {
		t.Errorf("DatabaseURL = %q, want %q", got, want)
	}
}

// TestDatabaseURLFallsBackToDatabaseURL: без PGHOST используется обычный
// DATABASE_URL (локальная разработка и тесты).
func TestDatabaseURLFallsBackToDatabaseURL(t *testing.T) {
	t.Setenv("PGHOST", "")
	t.Setenv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/test_lab5db?sslmode=disable")

	if got := Load().DatabaseURL; got != "postgres://postgres:postgres@localhost:5432/test_lab5db?sslmode=disable" {
		t.Errorf("DatabaseURL = %q, want DATABASE_URL value", got)
	}
}
