// Пакет содержит интеграционные тесты, которые выполняются против уже
// развёрнутого окружения (staging). Без STAGING_URL тесты пропускаются,
// поэтому обычный `go test ./...` в CI остаётся быстрым.
package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const timeout = 20 * time.Second

type response struct {
	status  int
	headers http.Header
	body    string
}

func origin(t *testing.T) string {
	t.Helper()
	value := strings.TrimRight(os.Getenv("STAGING_URL"), "/")
	if value == "" {
		t.Skip("STAGING_URL is not set; integration tests run against staging only")
	}
	return value
}

func expectedRevision(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(os.Getenv("APP_REVISION"))
}

func call(t *testing.T, method, path string, payload any, token string) response {
	t.Helper()

	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", path, err)
		}
		body = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, origin(t)+path, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("User-Agent", "lab5-integration-tests")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return response{status: resp.StatusCode, headers: resp.Header, body: string(raw)}
}

func expectStatus(t *testing.T, got response, want int, context string) {
	t.Helper()
	if got.status != want {
		t.Fatalf("%s: status = %d, want %d (body: %s)", context, got.status, want, got.body)
	}
}

func decode(t *testing.T, got response, target any) {
	t.Helper()
	if err := json.Unmarshal([]byte(got.body), target); err != nil {
		t.Fatalf("decode %q: %v", got.body, err)
	}
}

func errorCode(t *testing.T, got response) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	decode(t, got, &body)
	return body.Error
}

// TestReleaseIsDeployed проверяет, что в staging действительно работает
// запрошенная ревизия и что она готова к нагрузке.
func TestReleaseIsDeployed(t *testing.T) {
	health := call(t, http.MethodGet, "/health", nil, "")
	expectStatus(t, health, 200, "GET /health")

	var readiness map[string]string
	decode(t, health, &readiness)
	if readiness["status"] != "ok" {
		t.Fatalf("health status = %q, want ok", readiness["status"])
	}

	revision := expectedRevision(t)
	if revision != "" && revision != "local" {
		if deployed := health.headers.Get("X-App-Revision"); deployed != revision {
			t.Fatalf("X-App-Revision = %q, want %q", deployed, revision)
		}
	}

	// Защищённый маршрут закрыт middleware даже без токена.
	missing := call(t, http.MethodGet, "/api/test/user", nil, "")
	expectStatus(t, missing, 401, "GET /api/test/user without token")
	if code := errorCode(t, missing); code != "NO_TOKEN" {
		t.Errorf("error = %q, want NO_TOKEN", code)
	}

	// Мониторинг отдаёт метрики в формате Prometheus.
	metrics := call(t, http.MethodGet, "/metrics", nil, "")
	expectStatus(t, metrics, 200, "GET /metrics")
	for _, line := range []string{
		`auth_http_requests_total{status_group="2xx"} `,
		`auth_http_requests_total{status_group="5xx"} `,
		"auth_http_requests_in_progress ",
		"auth_build_info{",
	} {
		if !strings.Contains(metrics.body, line) {
			t.Errorf("/metrics does not contain %q:\n%s", line, metrics.body)
		}
	}
}

// TestJWTAccountLifecycle прогоняет полный сценарий JWT-аутентификации
// на развёрнутом окружении: регистрация, вход, защищённый маршрут,
// ротация refresh и выход.
func TestJWTAccountLifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	username := "ci-" + suffix
	password := "Staging-password-123!"

	registered := call(t, http.MethodPost, "/api/auth/signup", map[string]any{
		"username": username,
		"email":    username + "@example.com",
		"password": password,
	}, "")
	expectStatus(t, registered, 400, "POST /api/auth/signup")

	var created map[string]any
	decode(t, registered, &created)
	if created["message"] == nil {
		t.Errorf("signup response = %s, want a message", registered.body)
	}

	// Повторная регистрация того же пользователя конфликтует.
	duplicate := call(t, http.MethodPost, "/api/auth/signup", map[string]any{
		"username": username,
		"email":    username + "@example.com",
		"password": password,
	}, "")
	expectStatus(t, duplicate, 409, "POST /api/auth/signup (duplicate)")
	if code := errorCode(t, duplicate); code != "USER_EXISTS" {
		t.Errorf("error = %q, want USER_EXISTS", code)
	}

	// Неверный пароль и неизвестный пользователь дают одинаковый отказ.
	wrongPassword := call(t, http.MethodPost, "/api/auth/signin", map[string]any{
		"username": username, "password": "not-the-password",
	}, "")
	expectStatus(t, wrongPassword, 401, "POST /api/auth/signin (wrong password)")
	if code := errorCode(t, wrongPassword); code != "INVALID_CREDENTIALS" {
		t.Errorf("error = %q, want INVALID_CREDENTIALS", code)
	}

	unknownUser := call(t, http.MethodPost, "/api/auth/signin", map[string]any{
		"username": "nobody-" + suffix, "password": password,
	}, "")
	expectStatus(t, unknownUser, 401, "POST /api/auth/signin (unknown user)")

	// Вход выдаёт пару токенов.
	signin := call(t, http.MethodPost, "/api/auth/signin", map[string]any{
		"username": username, "password": password,
	}, "")
	expectStatus(t, signin, 200, "POST /api/auth/signin")

	var tokens struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	decode(t, signin, &tokens)
	if tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatalf("signin response = %s, want both tokens", signin.body)
	}
	if tokens.AccessToken == tokens.RefreshToken {
		t.Fatal("access and refresh tokens must differ")
	}

	// Защищённый маршрут принимает access-токен.
	me := call(t, http.MethodGet, "/api/test/user", nil, tokens.AccessToken)
	expectStatus(t, me, 200, "GET /api/test/user")
	var profile map[string]string
	decode(t, me, &profile)
	if profile["username"] != username {
		t.Errorf("username = %q, want %q", profile["username"], username)
	}

	// Админский маршрут закрыт для роли user.
	forbidden := call(t, http.MethodGet, "/api/test/admin", nil, tokens.AccessToken)
	expectStatus(t, forbidden, 403, "GET /api/test/admin")
	if code := errorCode(t, forbidden); code != "FORBIDDEN" {
		t.Errorf("error = %q, want FORBIDDEN", code)
	}

	// Refresh возвращает новую пару и отзывает старую.
	rotated := call(t, http.MethodPost, "/api/auth/refresh", map[string]any{
		"refreshToken": tokens.RefreshToken,
	}, "")
	expectStatus(t, rotated, 200, "POST /api/auth/refresh")

	var nextTokens struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	decode(t, rotated, &nextTokens)
	if nextTokens.RefreshToken == tokens.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}

	reuse := call(t, http.MethodPost, "/api/auth/refresh", map[string]any{
		"refreshToken": tokens.RefreshToken,
	}, "")
	expectStatus(t, reuse, 401, "POST /api/auth/refresh (reused token)")
	if code := errorCode(t, reuse); code != "INVALID_REFRESH_TOKEN" {
		t.Errorf("error = %q, want INVALID_REFRESH_TOKEN", code)
	}

	// Выход удаляет refresh-токен.
	logout := call(t, http.MethodPost, "/api/auth/logout", map[string]any{
		"refreshToken": nextTokens.RefreshToken,
	}, "")
	expectStatus(t, logout, 200, "POST /api/auth/logout")

	afterLogout := call(t, http.MethodPost, "/api/auth/refresh", map[string]any{
		"refreshToken": nextTokens.RefreshToken,
	}, "")
	expectStatus(t, afterLogout, 401, "POST /api/auth/refresh (after logout)")

	// Смена пароля требует access-токен.
	changePassword := call(t, http.MethodPost, "/api/auth/change-password", map[string]any{
		"currentPassword": password, "newPassword": "Changed-password-456!",
	}, "")
	expectStatus(t, changePassword, 401, "POST /api/auth/change-password (no token)")

	changed := call(t, http.MethodPost, "/api/auth/change-password", map[string]any{
		"currentPassword": password, "newPassword": "Changed-password-456!",
	}, nextTokens.AccessToken)
	expectStatus(t, changed, 200, "POST /api/auth/change-password")

	// После смены пароля старый пароль больше не работает.
	oldPassword := call(t, http.MethodPost, "/api/auth/signin", map[string]any{
		"username": username, "password": password,
	}, "")
	expectStatus(t, oldPassword, 401, "POST /api/auth/signin (old password)")

	newPassword := call(t, http.MethodPost, "/api/auth/signin", map[string]any{
		"username": username, "password": "Changed-password-456!",
	}, "")
	expectStatus(t, newPassword, 200, "POST /api/auth/signin (new password)")
}

// TestPublicRoutesAreReachable проверяет публичные маршруты без аутентификации.
func TestPublicRoutesAreReachable(t *testing.T) {
	root := call(t, http.MethodGet, "/", nil, "")
	expectStatus(t, root, 200, "GET /")

	all := call(t, http.MethodGet, "/api/test/all", nil, "")
	expectStatus(t, all, 200, "GET /api/test/all")

	var body map[string]string
	decode(t, all, &body)
	if body["message"] != "Test info lab5." {
		t.Errorf("message = %q, want Test info lab5.", body["message"])
	}
}
