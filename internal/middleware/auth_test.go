package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

func manager() *token.Manager {
	return token.NewManager("middleware-secret", 15*time.Minute, 7*24*time.Hour)
}

func user() *models.User {
	return &models.User{ID: 7, Username: "alice", Roles: []string{"user"}}
}

func do(t *testing.T, handler http.Handler, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/test/user", nil)
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid error body %q: %v", rec.Body.String(), err)
	}
	return body.Error
}

func TestRequireAuthRejectsMissingToken(t *testing.T) {
	handler := RequireAuth(manager())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec := do(t, handler, nil)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if got := errorCode(t, rec); got != "NO_TOKEN" {
		t.Errorf("error = %q, want NO_TOKEN", got)
	}
}

func TestRequireAuthRejectsMalformedTokens(t *testing.T) {
	handler := RequireAuth(manager())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, value := range []string{"Bearer", "Bearer ", "Bearer not-a-jwt", "Basic abc"} {
		rec := do(t, handler, func(r *http.Request) {
			r.Header.Set("Authorization", value)
		})
		if value == "Bearer" || value == "Bearer " || value == "Basic abc" {
			// без корректного Bearer — отсутствие токена
			if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "NO_TOKEN" {
				t.Errorf("%q: status=%d error=%s, want 401 NO_TOKEN", value, rec.Code, rec.Body.String())
			}
			continue
		}
		if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "TOKEN_INVALID" {
			t.Errorf("%q: status=%d error=%s, want 401 TOKEN_INVALID", value, rec.Code, rec.Body.String())
		}
	}
}

func TestRequireAuthRejectsExpiredToken(t *testing.T) {
	expired := token.NewManager("middleware-secret", -time.Second, time.Hour)
	raw, err := expired.GenerateAccess(user())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	handler := RequireAuth(manager())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(t, handler, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+raw)
	})

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if got := errorCode(t, rec); got != "TOKEN_EXPIRED" {
		t.Errorf("error = %q, want TOKEN_EXPIRED", got)
	}
}

func TestRequireAuthRejectsWrongSecretAndAlgorithm(t *testing.T) {
	other := token.NewManager("another-secret", 15*time.Minute, time.Hour)
	raw, err := other.GenerateAccess(user())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	handler := RequireAuth(manager())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(t, handler, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+raw)
	})

	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "TOKEN_INVALID" {
		t.Fatalf("status=%d error=%s, want 401 TOKEN_INVALID", rec.Code, rec.Body.String())
	}
}

func TestRequireAuthAcceptsAuthorizationHeader(t *testing.T) {
	raw, err := manager().GenerateAccess(user())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	handler := RequireAuth(manager())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFrom(r.Context())
		if !ok {
			t.Error("claims are missing in context")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if claims.Username != "alice" || claims.UserID != 7 {
			t.Errorf("claims = %+v, want alice/7", claims)
		}
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(t, handler, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+raw)
	})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestRequireAuthAcceptsLegacyXAccessTokenHeader(t *testing.T) {
	raw, err := manager().GenerateAccess(user())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	handler := RequireAuth(manager())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(t, handler, func(r *http.Request) {
		r.Header.Set("x-access-token", raw)
	})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestRequireRoleForbidsMissingRole(t *testing.T) {
	raw, err := manager().GenerateAccess(user())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	handler := RequireRole(manager(), "admin")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(t, handler, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+raw)
	})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if got := errorCode(t, rec); got != "FORBIDDEN" {
		t.Errorf("error = %q, want FORBIDDEN", got)
	}
}

func TestRequireRoleAllowsUserWithRole(t *testing.T) {
	admin := &models.User{ID: 8, Username: "root", Roles: []string{"admin"}}
	raw, err := manager().GenerateAccess(admin)
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	handler := RequireRole(manager(), "admin")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(t, handler, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+raw)
	})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestRequireRoleStillNeedsToken(t *testing.T) {
	handler := RequireRole(manager(), "admin")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := do(t, handler, nil)

	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "NO_TOKEN" {
		t.Fatalf("status=%d error=%s, want 401 NO_TOKEN", rec.Code, rec.Body.String())
	}
}
