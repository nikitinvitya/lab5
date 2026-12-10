package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/repository"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

// fakeRepo реализует Repository на памяти, чтобы тестировать бизнес-логику
// без PostgreSQL.
type fakeRepo struct {
	users     map[string]*models.User // username -> user
	byID      map[int64]*models.User
	refresh   map[string]*models.RefreshToken // hash -> token
	createErr error
	nextID    int64

	deletedHashes   []string
	deletedByUserID []int64
	updatedPassword string
	replacedHashes  []string
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		users:   map[string]*models.User{},
		byID:    map[int64]*models.User{},
		refresh: map[string]*models.RefreshToken{},
		nextID:  1,
	}
}

func (f *fakeRepo) CreateUser(_ context.Context, username, email, passwordHash string, roles []string) (*models.User, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	user := &models.User{
		ID: f.nextID, Username: username, Email: email,
		PasswordHash: passwordHash, Roles: roles, CreatedAt: time.Now(),
	}
	f.nextID++
	f.users[username] = user
	f.byID[user.ID] = user
	return user, nil
}

func (f *fakeRepo) GetUserByUsername(_ context.Context, username string) (*models.User, error) {
	user, ok := f.users[username]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return user, nil
}

func (f *fakeRepo) GetUserByID(_ context.Context, id int64) (*models.User, error) {
	user, ok := f.byID[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return user, nil
}

func (f *fakeRepo) UpdatePassword(_ context.Context, id int64, passwordHash string) error {
	user, ok := f.byID[id]
	if !ok {
		return repository.ErrNotFound
	}
	user.PasswordHash = passwordHash
	f.updatedPassword = passwordHash
	return nil
}

func (f *fakeRepo) ReplaceRefreshToken(_ context.Context, userID int64, tokenHash string, expiresAt time.Time) error {
	for hash, stored := range f.refresh {
		if stored.UserID == userID {
			delete(f.refresh, hash)
		}
	}
	f.replacedHashes = append(f.replacedHashes, tokenHash)
	f.refresh[tokenHash] = &models.RefreshToken{
		ID: int64(len(f.refresh) + 1), UserID: userID, TokenHash: tokenHash, ExpiresAt: expiresAt,
	}
	return nil
}

func (f *fakeRepo) GetRefreshToken(_ context.Context, tokenHash string) (*models.RefreshToken, error) {
	stored, ok := f.refresh[tokenHash]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return stored, nil
}

func (f *fakeRepo) DeleteRefreshToken(_ context.Context, tokenHash string) error {
	delete(f.refresh, tokenHash)
	f.deletedHashes = append(f.deletedHashes, tokenHash)
	return nil
}

func (f *fakeRepo) DeleteRefreshTokensByUserID(_ context.Context, userID int64) error {
	for hash, stored := range f.refresh {
		if stored.UserID == userID {
			delete(f.refresh, hash)
		}
	}
	f.deletedByUserID = append(f.deletedByUserID, userID)
	return nil
}

func newTestService(t *testing.T) (*AuthService, *fakeRepo, *token.Manager) {
	t.Helper()
	repo := newFakeRepo()
	manager := token.NewManager("unit-test-secret", 15*time.Minute, 7*24*time.Hour)
	return NewAuthService(repo, manager), repo, manager
}

func mustSignup(t *testing.T, svc *AuthService, username string) {
	t.Helper()
	if err := svc.Signup(context.Background(), &models.SignupRequest{
		Username: username, Email: username + "@example.com", Password: "Correct-password-123!",
	}); err != nil {
		t.Fatalf("Signup: %v", err)
	}
}

func TestSignupValidatesRequiredFields(t *testing.T) {
	svc, _, _ := newTestService(t)

	for _, dto := range []*models.SignupRequest{
		{Email: "a@example.com", Password: "x"},
		{Username: "alice", Password: "x"},
		{Username: "alice", Email: "a@example.com"},
	} {
		if err := svc.Signup(context.Background(), dto); !errors.Is(err, ErrValidation) {
			t.Errorf("Signup(%+v) = %v, want ErrValidation", dto, err)
		}
	}
}

func TestSignupRejectsUnknownRole(t *testing.T) {
	svc, _, _ := newTestService(t)

	err := svc.Signup(context.Background(), &models.SignupRequest{
		Username: "alice", Email: "a@example.com", Password: "password", Roles: []string{"root"},
	})
	if !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("err = %v, want ErrInvalidRole", err)
	}
}

func TestSignupRejectsDuplicateUser(t *testing.T) {
	svc, repo, _ := newTestService(t)
	repo.createErr = repository.ErrUserExists

	err := svc.Signup(context.Background(), &models.SignupRequest{
		Username: "alice", Email: "a@example.com", Password: "password",
	})
	if !errors.Is(err, ErrUserExists) {
		t.Fatalf("err = %v, want ErrUserExists", err)
	}
}

func TestSignupStoresBcryptHashAndDefaultRole(t *testing.T) {
	svc, repo, _ := newTestService(t)
	const password = "Correct-password-123!"

	if err := svc.Signup(context.Background(), &models.SignupRequest{
		Username: "alice", Email: "a@example.com", Password: password,
	}); err != nil {
		t.Fatalf("Signup: %v", err)
	}

	stored := repo.users["alice"]
	if stored.PasswordHash == password {
		t.Fatal("password is stored in plain text")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(stored.PasswordHash), []byte(password)); err != nil {
		t.Fatalf("stored password is not a valid bcrypt hash: %v", err)
	}
	if len(stored.Roles) != 1 || stored.Roles[0] != "user" {
		t.Errorf("roles = %v, want [user]", stored.Roles)
	}
}

func TestSignupAcceptsExplicitAdminRole(t *testing.T) {
	svc, repo, _ := newTestService(t)

	if err := svc.Signup(context.Background(), &models.SignupRequest{
		Username: "root", Email: "root@example.com", Password: "password", Roles: []string{"admin"},
	}); err != nil {
		t.Fatalf("Signup: %v", err)
	}
	if got := repo.users["root"].Roles; len(got) != 1 || got[0] != "admin" {
		t.Errorf("roles = %v, want [admin]", got)
	}
}

func TestSigninRejectsUnknownUserAndWrongPassword(t *testing.T) {
	svc, _, _ := newTestService(t)
	mustSignup(t, svc, "alice")

	unknown, err := svc.Signin(context.Background(), &models.SigninRequest{Username: "bob", Password: "password"})
	if !errors.Is(err, ErrInvalidCredentials) || unknown != nil {
		t.Errorf("unknown user: resp=%v err=%v, want ErrInvalidCredentials", unknown, err)
	}

	wrong, err := svc.Signin(context.Background(), &models.SigninRequest{Username: "alice", Password: "wrong"})
	if !errors.Is(err, ErrInvalidCredentials) || wrong != nil {
		t.Errorf("wrong password: resp=%v err=%v, want ErrInvalidCredentials", wrong, err)
	}
}

func TestSigninIssuesTokenPairAndStoresHashedRefresh(t *testing.T) {
	svc, repo, manager := newTestService(t)
	mustSignup(t, svc, "alice")

	resp, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "Correct-password-123!",
	})
	if err != nil {
		t.Fatalf("Signin: %v", err)
	}

	claims, err := manager.ParseAccess(resp.AccessToken)
	if err != nil {
		t.Fatalf("access token is not valid: %v", err)
	}
	if claims.Username != "alice" {
		t.Errorf("claims username = %q, want alice", claims.Username)
	}
	if resp.RefreshToken == "" || len(resp.RefreshToken) != 64 {
		t.Fatalf("refresh token = %q, want 64 hex chars", resp.RefreshToken)
	}
	if resp.ID == 0 || resp.Email == "" {
		t.Errorf("unexpected profile in response: %+v", resp)
	}

	if _, ok := repo.refresh[resp.RefreshToken]; ok {
		t.Fatal("raw refresh token is stored in the database")
	}
	if _, ok := repo.refresh[token.HashRefresh(resp.RefreshToken)]; !ok {
		t.Fatal("refresh token hash was not stored")
	}
	for _, stored := range repo.refresh {
		if stored.UserID != 1 {
			t.Errorf("refresh belongs to user %d, want 1", stored.UserID)
		}
		if until := time.Until(stored.ExpiresAt); until < 6*24*time.Hour {
			t.Errorf("refresh TTL = %s, want ~168h", until)
		}
	}
}

func TestRefreshRejectsMissingAndUnknownToken(t *testing.T) {
	svc, _, _ := newTestService(t)

	if _, err := svc.Refresh(context.Background(), ""); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("empty refresh = %v, want ErrInvalidRefreshToken", err)
	}
	if _, err := svc.Refresh(context.Background(), strings.Repeat("f", 64)); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Errorf("unknown refresh = %v, want ErrInvalidRefreshToken", err)
	}
}

func TestRefreshRejectsExpiredTokenAndRemovesIt(t *testing.T) {
	svc, repo, _ := newTestService(t)
	mustSignup(t, svc, "alice")

	raw := strings.Repeat("aa", 32)
	hash := token.HashRefresh(raw)
	repo.refresh[hash] = &models.RefreshToken{
		ID: 1, UserID: 1, TokenHash: hash, ExpiresAt: time.Now().Add(-time.Minute),
	}

	if _, err := svc.Refresh(context.Background(), raw); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("err = %v, want ErrInvalidRefreshToken", err)
	}
	if _, ok := repo.refresh[hash]; ok {
		t.Fatal("expired refresh token was not deleted")
	}
}

func TestRefreshRotatesTokenPair(t *testing.T) {
	svc, repo, _ := newTestService(t)
	mustSignup(t, svc, "alice")

	first, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "Correct-password-123!",
	})
	if err != nil {
		t.Fatalf("Signin: %v", err)
	}

	second, err := svc.Refresh(context.Background(), first.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}

	if _, ok := repo.refresh[token.HashRefresh(first.RefreshToken)]; ok {
		t.Fatal("previous refresh token is still valid")
	}
	if _, ok := repo.refresh[token.HashRefresh(second.RefreshToken)]; !ok {
		t.Fatal("new refresh token was not stored")
	}
	if _, err := svc.Refresh(context.Background(), first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("reuse of old refresh = %v, want ErrInvalidRefreshToken", err)
	}
}

func TestLogoutDeletesRefreshHash(t *testing.T) {
	svc, repo, _ := newTestService(t)
	mustSignup(t, svc, "alice")

	resp, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "Correct-password-123!",
	})
	if err != nil {
		t.Fatalf("Signin: %v", err)
	}

	if err := svc.Logout(context.Background(), resp.RefreshToken); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, ok := repo.refresh[token.HashRefresh(resp.RefreshToken)]; ok {
		t.Fatal("refresh token survived logout")
	}
	if err := svc.Logout(context.Background(), ""); err != nil {
		t.Errorf("logout with empty token = %v, want nil", err)
	}
}

func TestSigninReplacesPreviousRefreshOfSameUser(t *testing.T) {
	svc, repo, _ := newTestService(t)
	mustSignup(t, svc, "alice")

	first, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "Correct-password-123!",
	})
	if err != nil {
		t.Fatalf("first Signin: %v", err)
	}
	if _, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "Correct-password-123!",
	}); err != nil {
		t.Fatalf("second Signin: %v", err)
	}

	if len(repo.refresh) != 1 {
		t.Fatalf("stored refresh tokens = %d, want 1", len(repo.refresh))
	}
	if _, ok := repo.refresh[token.HashRefresh(first.RefreshToken)]; ok {
		t.Fatal("previous session still has a valid refresh token")
	}
}

func TestChangePasswordValidatesCurrentPassword(t *testing.T) {
	svc, _, _ := newTestService(t)
	mustSignup(t, svc, "alice")

	err := svc.ChangePassword(context.Background(), 1, "wrong", "New-password-456!")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
}

func TestChangePasswordRequiresNewPassword(t *testing.T) {
	svc, _, _ := newTestService(t)
	mustSignup(t, svc, "alice")

	if err := svc.ChangePassword(context.Background(), 1, "Correct-password-123!", ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}

func TestChangePasswordRevokesRefreshTokens(t *testing.T) {
	svc, repo, manager := newTestService(t)
	mustSignup(t, svc, "alice")

	session, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "Correct-password-123!",
	})
	if err != nil {
		t.Fatalf("Signin: %v", err)
	}

	if err := svc.ChangePassword(context.Background(), 1, "Correct-password-123!", "New-password-456!"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if len(repo.refresh) != 0 {
		t.Fatalf("refresh tokens after password change = %d, want 0", len(repo.refresh))
	}
	if repo.updatedPassword == "" {
		t.Fatal("password hash was not updated")
	}

	if _, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "Correct-password-123!",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password still works: %v", err)
	}
	if _, err := svc.Signin(context.Background(), &models.SigninRequest{
		Username: "alice", Password: "New-password-456!",
	}); err != nil {
		t.Fatalf("new password does not work: %v", err)
	}

	if _, err := svc.Refresh(context.Background(), session.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("refresh survived password change: %v", err)
	}

	claims, err := manager.ParseAccess(session.AccessToken)
	if err != nil || claims.UserID != 1 {
		t.Fatalf("access token should stay parseable until exp: %v", err)
	}
}

func TestChangePasswordUnknownUser(t *testing.T) {
	svc, _, _ := newTestService(t)

	if err := svc.ChangePassword(context.Background(), 99, "a", "b"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
}
