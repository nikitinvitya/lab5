package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nikitsinviktar/web_service/lab5/internal/middleware"
	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
	"time"
)

type fakePinger struct {
	err    error
	called int
}

func (p *fakePinger) PingContext(context.Context) error {
	p.called++
	return p.err
}

func get(t *testing.T, handler http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestHealthReportsReadyService(t *testing.T) {
	db := &fakePinger{}
	h := NewHealthHandler(db, "abc123")

	rec := get(t, http.HandlerFunc(h.Health), "/health")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("X-App-Revision"); got != "abc123" {
		t.Errorf("X-App-Revision = %q, want abc123", got)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %q, want ok", body["status"])
	}
	if db.called != 1 {
		t.Errorf("db ping calls = %d, want 1", db.called)
	}
}

func TestHealthReportsUnavailableWhenDatabaseDown(t *testing.T) {
	h := NewHealthHandler(&fakePinger{err: errors.New("connection refused")}, "abc123")

	rec := get(t, http.HandlerFunc(h.Health), "/health")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if got := rec.Header().Get("X-App-Revision"); got != "abc123" {
		t.Errorf("X-App-Revision = %q, want revision even when unhealthy", got)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["status"] != "unavailable" {
		t.Errorf("status = %q, want unavailable", body["status"])
	}
}

func TestHealthOmitsRevisionHeaderWhenUnknown(t *testing.T) {
	h := NewHealthHandler(&fakePinger{}, "")

	rec := get(t, http.HandlerFunc(h.Health), "/health")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("X-App-Revision"); got != "" {
		t.Errorf("X-App-Revision = %q, want empty", got)
	}
}

func TestRegisterRoutesExposesHealthAndMetrics(t *testing.T) {
	metrics := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("auth_http_requests_total{status_group=\"2xx\"} 0\n"))
	})

	mux := http.NewServeMux()
	NewHealthHandler(&fakePinger{}, "abc123").RegisterRoutes(mux, metrics)

	if rec := get(t, mux, "/health"); rec.Code != http.StatusOK {
		t.Errorf("GET /health = %d, want 200", rec.Code)
	}
	rec := get(t, mux, "/metrics")
	if rec.Code != http.StatusOK {
		t.Errorf("GET /metrics = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got == "" {
		t.Error("GET /metrics returned an empty body")
	}
}

func TestBoardPublicRouteNeedsNoToken(t *testing.T) {
	mux := http.NewServeMux()
	NewBoardHandler().RegisterRoutes(mux,
		middleware.RequireAuth(token.NewManager("s", time.Minute, time.Hour)),
		middleware.RequireRole(token.NewManager("s", time.Minute, time.Hour), "admin"))

	rec := get(t, mux, "/api/test/all")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["message"] != "Test info lab5." {
		t.Errorf("message = %q, want Test info lab5.", body["message"])
	}
}

func TestUserBoardReturnsUsernameFromToken(t *testing.T) {
	tokens := token.NewManager("board-secret", time.Minute, time.Hour)
	mux := http.NewServeMux()
	NewBoardHandler().RegisterRoutes(mux, middleware.RequireAuth(tokens), middleware.RequireRole(tokens, "admin"))

	missing := get(t, mux, "/api/test/user")
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("without token status = %d, want 401", missing.Code)
	}

	raw, err := tokens.GenerateAccess(&models.User{ID: 3, Username: "alice", Roles: []string{"user"}})
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/test/user", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["username"] != "alice" {
		t.Errorf("username = %q, want alice", body["username"])
	}
}

func TestAdminBoardIsClosedForPlainUser(t *testing.T) {
	tokens := token.NewManager("board-secret", time.Minute, time.Hour)
	mux := http.NewServeMux()
	NewBoardHandler().RegisterRoutes(mux, middleware.RequireAuth(tokens), middleware.RequireRole(tokens, "admin"))

	raw, err := tokens.GenerateAccess(&models.User{ID: 3, Username: "alice", Roles: []string{"user"}})
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/test/admin", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if got := errorOf(t, rec); got != "FORBIDDEN" {
		t.Errorf("error = %q, want FORBIDDEN", got)
	}
}
