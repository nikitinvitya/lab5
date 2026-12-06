package config

import (
	"fmt"
	"os"
	"time"
)

type Config struct {
	Port            string
	DatabaseURL     string
	JWTSecret       string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	// AppRevision — SHA коммита, который развернут в этом процессе.
	// CI сверяет его с X-App-Revision в /health, чтобы убедиться,
	// что нужная версия действительно опубликована.
	AppRevision string
}

func Load() *Config {
	return &Config{
		Port:            getenv("PORT", "8080"),
		DatabaseURL:     databaseURL(),
		JWTSecret:       getenv("JWT_SECRET", "test-lab5-secret-key"),
		AccessTokenTTL:  getDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL: getDuration("REFRESH_TOKEN_TTL", 7*24*time.Hour),
		AppRevision:     appRevision(),
	}
}

// databaseURL возвращает строку подключения к PostgreSQL.
//
// Приложение собрано на pgx и запускается в том числе на Render, где удобнее
// передавать реквизиты базы отдельными переменными PGHOST/PGPORT/PGUSER/
// PGPASSWORD/PGDATABASE (из fromDatabase), а имя логической базы — своей
// переменной PGDATABASE. Render не подставляет $VAR внутри значения другой
// переменной, поэтому URL собирается здесь, а не в render.yaml.
//
// Если PGHOST не задан, используется обычный DATABASE_URL (локальная разработка
// и тесты).
func databaseURL() string {
	host := os.Getenv("PGHOST")
	if host == "" {
		return getenv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/test_lab5db?sslmode=disable")
	}
	port := getenv("PGPORT", "5432")
	user := os.Getenv("PGUSER")
	db := getenv("PGDATABASE", "postgres")
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=require",
		user, os.Getenv("PGPASSWORD"), host, port, db)
}

// appRevision берёт APP_REVISION (локально и вручную) либо RENDER_GIT_COMMIT,
// который Render подставляет автоматически при деплое образа.
func appRevision() string {
	return getenv("APP_REVISION", os.Getenv("RENDER_GIT_COMMIT"))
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
