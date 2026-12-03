// Package integration проверяет уже поднятый staging: контейнеры приложения
// и PostgreSQL из staging.compose.yaml. Тесты пропускаются без STAGING_URL.
package integration

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/nikitsinviktar/web_service/lab5/internal/httpcheck"
)

func staging(t *testing.T) string {
	t.Helper()
	origin := os.Getenv("STAGING_URL")
	if origin == "" {
		t.Skip("STAGING_URL is not set; run against a live staging environment")
	}
	return origin
}

func call(t *testing.T, origin, method, path string, opts httpcheck.Options, want int) map[string]any {
	t.Helper()
	status, _, body, err := httpcheck.Request(method, origin+path, opts)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	if status != want {
		t.Fatalf("%s %s: status = %d, want %d (%s)", method, path, status, want, body)
	}
	var payload map[string]any
	if body != "" {
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("%s %s: invalid JSON %q: %v", method, path, body, err)
		}
	}
	return payload
}

func randomHex(t *testing.T, bytes int) string {
	t.Helper()
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return hex.EncodeToString(buf)
}

// TestReleaseReady сверяет ревизию на /health, Bearer-защиту и /metrics —
// тот же контракт, что проверяет deploy-скрипт в production.
func TestReleaseReady(t *testing.T) {
	origin := staging(t)
	revision := os.Getenv("APP_REVISION")
	if revision == "" {
		t.Skip("APP_REVISION is not set")
	}
	if err := httpcheck.CheckRelease(origin, revision); err != nil {
		t.Fatal(err)
	}
}

// TestJWTLifecycle прогоняет полный жизненный цикл JWT-сессии.
func TestJWTLifecycle(t *testing.T) {
	origin := staging(t)
	username := "ci-" + randomHex(t, 6)
	password := randomHex(t, 16)

	body := call(t, origin, http.MethodPost, "/api/auth/signup", httpcheck.Options{
		Payload: map[string]any{
			"username": username, "email": username + "@example.com", "password": password,
		},
	}, http.StatusCreated)
	_ = body

	call(t, origin, http.MethodPost, "/api/auth/signup", httpcheck.Options{
		Payload: map[string]any{
			"username": username, "email": username + "@example.com", "password": password,
		},
	}, http.StatusConflict)

	call(t, origin, http.MethodPost, "/api/auth/signin", httpcheck.Options{
		Payload: map[string]any{"username": username, "password": "wrong"},
	}, http.StatusUnauthorized)

	tokens := call(t, origin, http.MethodPost, "/api/auth/signin", httpcheck.Options{
		Payload: map[string]any{"username": username, "password": password},
	}, http.StatusOK)
	access, _ := tokens["accessToken"].(string)
	refresh, _ := tokens["refreshToken"].(string)
	if access == "" || refresh == "" {
		t.Fatalf("signin did not return a token pair: %v", tokens)
	}

	guard := call(t, origin, http.MethodGet, "/api/test/user", httpcheck.Options{}, http.StatusUnauthorized)
	if guard["error"] != "NO_TOKEN" {
		t.Fatalf("guard error = %v, want NO_TOKEN", guard["error"])
	}

	profile := call(t, origin, http.MethodGet, "/api/test/user", httpcheck.Options{Token: access}, http.StatusOK)
	if profile["username"] != username {
		t.Fatalf("profile username = %v, want %s", profile["username"], username)
	}

	call(t, origin, http.MethodGet, "/api/test/admin", httpcheck.Options{Token: access}, http.StatusForbidden)

	rotated := call(t, origin, http.MethodPost, "/api/auth/refresh", httpcheck.Options{
		Payload: map[string]any{"refreshToken": refresh},
	}, http.StatusOK)
	rotatedAccess, _ := rotated["accessToken"].(string)
	rotatedRefresh, _ := rotated["refreshToken"].(string)
	if rotatedRefresh == "" || rotatedRefresh == refresh {
		t.Fatalf("refresh token was not rotated: %v", rotated)
	}

	call(t, origin, http.MethodPost, "/api/auth/refresh", httpcheck.Options{
		Payload: map[string]any{"refreshToken": refresh},
	}, http.StatusUnauthorized)

	call(t, origin, http.MethodPost, "/api/auth/change-password", httpcheck.Options{
		Token:   rotatedAccess,
		Payload: map[string]any{"currentPassword": password, "newPassword": password + "-new"},
	}, http.StatusOK)

	// Смена пароля отзывает refresh-токены.
	call(t, origin, http.MethodPost, "/api/auth/refresh", httpcheck.Options{
		Payload: map[string]any{"refreshToken": rotatedRefresh},
	}, http.StatusUnauthorized)

	next := call(t, origin, http.MethodPost, "/api/auth/signin", httpcheck.Options{
		Payload: map[string]any{"username": username, "password": password + "-new"},
	}, http.StatusOK)
	finalAccess, _ := next["accessToken"].(string)
	finalRefresh, _ := next["refreshToken"].(string)

	call(t, origin, http.MethodPost, "/api/auth/logout", httpcheck.Options{
		Payload: map[string]any{"refreshToken": finalRefresh},
	}, http.StatusOK)

	call(t, origin, http.MethodPost, "/api/auth/refresh", httpcheck.Options{
		Payload: map[string]any{"refreshToken": finalRefresh},
	}, http.StatusUnauthorized)

	// Access-токен живёт до истечения TTL даже после logout.
	call(t, origin, http.MethodGet, "/api/test/user", httpcheck.Options{Token: finalAccess}, http.StatusOK)
}
