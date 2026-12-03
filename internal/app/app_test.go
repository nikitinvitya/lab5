package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/handler"
	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/service"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

// fakeAuth implements handler.AuthService, fakePinger — handler.Pinger,
// чтобы собрать роутер без PostgreSQL.
type fakeAuth struct {
	signupErr  error
	signinResp *models.AuthResponse
	signinErr  error
	refreshErr error
}

func (f *fakeAuth) Signup(context.Context, *models.SignupRequest) error { return f.signupErr }

func (f *fakeAuth) Signin(context.Context, *models.SigninRequest) (*models.AuthResponse, error) {
	return f.signinResp, f.signinErr
}

func (f *fakeAuth) Refresh(context.Context, string) (*models.AuthResponse, error) {
	return f.signinResp, f.refreshErr
}

func (f *fakeAuth) Logout(context.Context, string) error { return nil }

func (f *fakeAuth) ChangePassword(context.Context, int64, string, string) error { return nil }

type fakePinger struct{ err error }

func (f fakePinger) PingContext(context.Context) error { return f.err }

func newTestRouter(auth handler.AuthService, pinger handler.Pinger, revision string) http.Handler {
	return NewRouter(Dependencies{
		Auth:     auth,
		Pinger:   pinger,
		Tokens:   token.NewManager("test-secret", 15*time.Minute, time.Hour),
		Revision: revision,
	})
}

func do(t *testing.T, router http.Handler, method, path string, payload any, bearer string) *httptest.ResponseRecorder {
	t.Helper()

	var body *strings.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		body = strings.NewReader(string(encoded))
	} else {
		body = strings.NewReader("")
	}

	req := httptest.NewRequest(method, path, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	return recorder
}

func decode(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON body %q: %v", recorder.Body.String(), err)
	}
	return payload
}

func issueToken(t *testing.T, roles ...string) string {
	t.Helper()
	raw, err := token.NewManager("test-secret", 15*time.Minute, time.Hour).
		GenerateAccess(&models.User{ID: 1, Username: "alice", Roles: roles})
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}
	return raw
}

func TestProtectedBoardsAndRoleGating(t *testing.T) {
	router := newTestRouter(&fakeAuth{}, fakePinger{}, "")

	noToken := do(t, router, http.MethodGet, "/api/test/user", nil, "")
	if noToken.Code != http.StatusUnauthorized || decode(t, noToken)["error"] != "NO_TOKEN" {
		t.Fatalf("no token: %d %s", noToken.Code, noToken.Body.String())
	}

	withToken := do(t, router, http.MethodGet, "/api/test/user", nil, issueToken(t, "user"))
	if withToken.Code != http.StatusOK || decode(t, withToken)["username"] != "alice" {
		t.Fatalf("user board: %d %s", withToken.Code, withToken.Body.String())
	}

	forbidden := do(t, router, http.MethodGet, "/api/test/admin", nil, issueToken(t, "user"))
	if forbidden.Code != http.StatusForbidden || decode(t, forbidden)["error"] != "FORBIDDEN" {
		t.Fatalf("user on admin board: %d %s", forbidden.Code, forbidden.Body.String())
	}

	allowed := do(t, router, http.MethodGet, "/api/test/admin", nil, issueToken(t, "admin"))
	if allowed.Code != http.StatusOK {
		t.Fatalf("admin board: %d %s", allowed.Code, allowed.Body.String())
	}
}

func TestAuthErrorMapping(t *testing.T) {
	cases := []struct {
		name    string
		auth    *fakeAuth
		path    string
		want    int
		code    string
		payload map[string]any
	}{
		{"signup validation", &fakeAuth{signupErr: service.ErrValidation}, "/api/auth/signup",
			http.StatusBadRequest, "VALIDATION_ERROR", map[string]any{"username": "a"}},
		{"signup duplicate", &fakeAuth{signupErr: service.ErrUserExists}, "/api/auth/signup",
			http.StatusConflict, "USER_EXISTS", map[string]any{"username": "a"}},
		{"signin bad password", &fakeAuth{signinErr: service.ErrInvalidCredentials}, "/api/auth/signin",
			http.StatusUnauthorized, "INVALID_CREDENTIALS", map[string]any{"username": "a"}},
		{"refresh reuse", &fakeAuth{refreshErr: service.ErrInvalidRefreshToken}, "/api/auth/refresh",
			http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", map[string]any{"refreshToken": "old"}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			router := newTestRouter(testCase.auth, fakePinger{}, "")
			recorder := do(t, router, http.MethodPost, testCase.path, testCase.payload, "")
			if recorder.Code != testCase.want {
				t.Fatalf("status = %d, want %d (%s)", recorder.Code, testCase.want, recorder.Body.String())
			}
			if got := decode(t, recorder)["error"]; got != testCase.code {
				t.Fatalf("error = %v, want %s", got, testCase.code)
			}
		})
	}
}

func TestChangePasswordRequiresBearer(t *testing.T) {
	router := newTestRouter(&fakeAuth{}, fakePinger{}, "")

	recorder := do(t, router, http.MethodPost, "/api/auth/change-password",
		map[string]any{"currentPassword": "a", "newPassword": "b"}, "")
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
}

func TestHealthAndMetrics(t *testing.T) {
	router := newTestRouter(&fakeAuth{}, fakePinger{}, "abc123")

	health := do(t, router, http.MethodGet, "/health", nil, "")
	if health.Code != http.StatusOK {
		t.Fatalf("health = %d, want 200", health.Code)
	}
	if health.Header().Get("X-App-Revision") != "abc123" {
		t.Fatalf("X-App-Revision = %q", health.Header().Get("X-App-Revision"))
	}

	do(t, router, http.MethodGet, "/api/test/all", nil, "")  // 2xx
	do(t, router, http.MethodGet, "/api/test/user", nil, "") // 401 -> 4xx

	metrics := do(t, router, http.MethodGet, "/metrics", nil, "")
	body := metrics.Body.String()
	for _, want := range []string{
		`auth_http_requests_total{status_group="2xx"} 2`,
		`auth_http_requests_total{status_group="4xx"} 1`,
		"auth_http_requests_in_progress 0",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics output misses %q:\n%s", want, body)
		}
	}

	// Скрейп /metrics не должен увеличивать собственные счётчики.
	again := do(t, router, http.MethodGet, "/metrics", nil, "")
	if !strings.Contains(again.Body.String(), `auth_http_requests_total{status_group="2xx"} 2`) {
		t.Fatalf("metrics scrape was counted:\n%s", again.Body.String())
	}
}

func TestHealthUnavailableWithoutDatabase(t *testing.T) {
	router := newTestRouter(&fakeAuth{}, fakePinger{err: context.DeadlineExceeded}, "")

	recorder := do(t, router, http.MethodGet, "/health", nil, "")
	if recorder.Code != http.StatusServiceUnavailable || decode(t, recorder)["status"] != "unavailable" {
		t.Fatalf("health = %d %s", recorder.Code, recorder.Body.String())
	}
}
