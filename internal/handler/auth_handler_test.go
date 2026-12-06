package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/middleware"
	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/service"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

// fakeAuthService подменяет сервис, чтобы проверить HTTP-слой отдельно.
type fakeAuthService struct {
	signupErr  error
	signin     *models.AuthResponse
	signinErr  error
	refresh    *models.AuthResponse
	refreshErr error
	logoutErr  error
	changeErr  error

	changeCalls int
	changeUser  int64
	changeOld   string
	changeNew   string
}

func (f *fakeAuthService) Signup(context.Context, *models.SignupRequest) error {
	return f.signupErr
}

func (f *fakeAuthService) Signin(context.Context, *models.SigninRequest) (*models.AuthResponse, error) {
	return f.signin, f.signinErr
}

func (f *fakeAuthService) Refresh(context.Context, string) (*models.AuthResponse, error) {
	return f.refresh, f.refreshErr
}

func (f *fakeAuthService) Logout(context.Context, string) error {
	return f.logoutErr
}

func (f *fakeAuthService) ChangePassword(_ context.Context, userID int64, current, next string) error {
	f.changeCalls++
	f.changeUser = userID
	f.changeOld = current
	f.changeNew = next
	return f.changeErr
}

func post(t *testing.T, handler http.Handler, body, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/auth/signup", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func signupHandler(svc AuthService) http.Handler {
	return http.HandlerFunc(NewAuthHandler(svc).Signup)
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid body %q: %v", rec.Body.String(), err)
	}
	return body.Error
}

func TestSignupRejectsInvalidJSON(t *testing.T) {
	h := signupHandler(&fakeAuthService{})
	rec := post(t, h, "{not json", "")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if got := errorOf(t, rec); got != "BAD_REQUEST" {
		t.Errorf("error = %q, want BAD_REQUEST", got)
	}
}

func TestSignupMapsServiceErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
		code string
	}{
		{"validation", service.ErrValidation, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"role", service.ErrInvalidRole, http.StatusBadRequest, "INVALID_ROLE"},
		{"duplicate", service.ErrUserExists, http.StatusConflict, "USER_EXISTS"},
		{"internal", errors.New("connection reset"), http.StatusInternalServerError, "INTERNAL_ERROR"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := signupHandler(&fakeAuthService{signupErr: tc.err})
			rec := post(t, h, `{"username":"alice","email":"a@example.com","password":"password"}`, "")

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if got := errorOf(t, rec); got != tc.code {
				t.Errorf("error = %q, want %q", got, tc.code)
			}
		})
	}
}

func TestSignupSuccess(t *testing.T) {
	h := signupHandler(&fakeAuthService{})
	rec := post(t, h, `{"username":"alice","email":"a@example.com","password":"password"}`, "")

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "User registered successfully!") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestSigninReturnsTokenPair(t *testing.T) {
	h := http.HandlerFunc(NewAuthHandler(&fakeAuthService{signin: &models.AuthResponse{
		ID: 1, Username: "alice", Email: "a@example.com", Roles: []string{"user"},
		AccessToken: "access.jwt.token", RefreshToken: strings.Repeat("a", 64),
	}}).Signin)
	rec := post(t, h, `{"username":"alice","password":"password"}`, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var body models.AuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.AccessToken != "access.jwt.token" || body.RefreshToken == "" {
		t.Errorf("response = %+v, want both tokens", body)
	}
}

func TestSigninMapsInvalidCredentials(t *testing.T) {
	h := http.HandlerFunc(NewAuthHandler(&fakeAuthService{signinErr: service.ErrInvalidCredentials}).Signin)
	rec := post(t, h, `{"username":"alice","password":"wrong"}`, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if got := errorOf(t, rec); got != "INVALID_CREDENTIALS" {
		t.Errorf("error = %q, want INVALID_CREDENTIALS", got)
	}
}

func TestRefreshRejectsUnknownToken(t *testing.T) {
	h := http.HandlerFunc(NewAuthHandler(&fakeAuthService{refreshErr: service.ErrInvalidRefreshToken}).Refresh)
	rec := post(t, h, `{"refreshToken":"deadbeef"}`, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if got := errorOf(t, rec); got != "INVALID_REFRESH_TOKEN" {
		t.Errorf("error = %q, want INVALID_REFRESH_TOKEN", got)
	}
}

func TestRefreshReturnsNewPair(t *testing.T) {
	h := http.HandlerFunc(NewAuthHandler(&fakeAuthService{refresh: &models.AuthResponse{
		ID: 1, Username: "alice", AccessToken: "new.access", RefreshToken: strings.Repeat("b", 64),
	}}).Refresh)
	rec := post(t, h, `{"refreshToken":"old"}`, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "new.access") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestLogoutSucceedsEvenWithUnknownToken(t *testing.T) {
	h := http.HandlerFunc(NewAuthHandler(&fakeAuthService{}).Logout)
	rec := post(t, h, `{"refreshToken":"anything"}`, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestChangePasswordRequiresAccessToken(t *testing.T) {
	serviceSpy := &fakeAuthService{}
	h := http.HandlerFunc(NewAuthHandler(serviceSpy).ChangePassword)
	rec := post(t, h, `{"currentPassword":"a","newPassword":"b"}`, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if serviceSpy.changeCalls != 0 {
		t.Error("service was called without authentication")
	}
}

func TestChangePasswordUsesClaimsAndReportsErrors(t *testing.T) {
	tokens := token.NewManager("handler-secret", 15*time.Minute, time.Hour)
	raw, err := tokens.GenerateAccess(&models.User{ID: 9, Username: "alice", Roles: []string{"user"}})
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	cases := []struct {
		name string
		err  error
		want int
		code string
	}{
		{"success", nil, http.StatusOK, ""},
		{"wrong password", service.ErrInvalidCredentials, http.StatusUnauthorized, "INVALID_CREDENTIALS"},
		{"empty new password", service.ErrValidation, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"internal", errors.New("db down"), http.StatusInternalServerError, "INTERNAL_ERROR"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			serviceSpy := &fakeAuthService{changeErr: tc.err}
			inner := NewAuthHandler(serviceSpy)
			handler := middleware.RequireAuth(tokens)(http.HandlerFunc(inner.ChangePassword))

			rec := post(t, handler, `{"currentPassword":"old-pass","newPassword":"new-pass"}`,
				"Bearer "+raw)

			if serviceSpy.changeCalls != 1 {
				t.Fatalf("ChangePassword calls = %d, want 1", serviceSpy.changeCalls)
			}
			if serviceSpy.changeUser != 9 || serviceSpy.changeOld != "old-pass" || serviceSpy.changeNew != "new-pass" {
				t.Errorf("call args = (%d, %q, %q), want (9, old-pass, new-pass)",
					serviceSpy.changeUser, serviceSpy.changeOld, serviceSpy.changeNew)
			}
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.code != "" && errorOf(t, rec) != tc.code {
				t.Errorf("error = %q, want %q", errorOf(t, rec), tc.code)
			}
		})
	}
}
