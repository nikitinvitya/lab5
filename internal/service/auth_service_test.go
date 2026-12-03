package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/repository"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

// fakeRepo — in-memory реализация Repository вместо PostgreSQL в юнит-тестах.
type fakeRepo struct {
	users   map[int64]*models.User
	byName  map[string]int64
	refresh map[string]*models.RefreshToken
	nextID  int64
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		users:   map[int64]*models.User{},
		byName:  map[string]int64{},
		refresh: map[string]*models.RefreshToken{},
		nextID:  1,
	}
}

func (f *fakeRepo) CreateUser(_ context.Context, username, email, passwordHash string, roles []string) (*models.User, error) {
	if _, exists := f.byName[username]; exists {
		return nil, repository.ErrUserExists
	}
	user := &models.User{
		ID: f.nextID, Username: username, Email: email,
		PasswordHash: passwordHash, Roles: append([]string(nil), roles...),
		CreatedAt: time.Now(),
	}
	f.nextID++
	f.users[user.ID] = user
	f.byName[username] = user.ID
	return user, nil
}

func (f *fakeRepo) GetUserByUsername(_ context.Context, username string) (*models.User, error) {
	id, ok := f.byName[username]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return f.users[id], nil
}

func (f *fakeRepo) GetUserByID(_ context.Context, id int64) (*models.User, error) {
	user, ok := f.users[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return user, nil
}

func (f *fakeRepo) UpdatePassword(_ context.Context, id int64, passwordHash string) error {
	user, ok := f.users[id]
	if !ok {
		return repository.ErrNotFound
	}
	user.PasswordHash = passwordHash
	return nil
}

func (f *fakeRepo) ReplaceRefreshToken(_ context.Context, userID int64, tokenHash string, expiresAt time.Time) error {
	f.deleteByUser(userID)
	f.refresh[tokenHash] = &models.RefreshToken{UserID: userID, TokenHash: tokenHash, ExpiresAt: expiresAt}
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
	return nil
}

func (f *fakeRepo) DeleteRefreshTokensByUserID(_ context.Context, userID int64) error {
	f.deleteByUser(userID)
	return nil
}

func (f *fakeRepo) deleteByUser(userID int64) {
	for hash, stored := range f.refresh {
		if stored.UserID == userID {
			delete(f.refresh, hash)
		}
	}
}

func newTestService(t *testing.T) (*AuthService, *fakeRepo) {
	t.Helper()
	repo := newFakeRepo()
	return NewAuthService(repo, token.NewManager("test-secret", 15*time.Minute, time.Hour)), repo
}

func seedUser(t *testing.T, service *AuthService, repo *fakeRepo, username, password string) *models.User {
	t.Helper()
	if err := service.Signup(context.Background(), &models.SignupRequest{
		Username: username, Email: username + "@example.com", Password: password,
	}); err != nil {
		t.Fatalf("Signup: %v", err)
	}
	user, err := repo.GetUserByUsername(context.Background(), username)
	if err != nil {
		t.Fatalf("seeded user not found: %v", err)
	}
	return user
}

func TestSignupValidationAndRoles(t *testing.T) {
	service, repo := newTestService(t)
	ctx := context.Background()

	if err := service.Signup(ctx, &models.SignupRequest{Username: "alice"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("missing fields: want ErrValidation, got %v", err)
	}
	if err := service.Signup(ctx, &models.SignupRequest{
		Username: "alice", Email: "a@example.com", Password: "secret", Roles: []string{"root"},
	}); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("unknown role: want ErrInvalidRole, got %v", err)
	}

	if err := service.Signup(ctx, &models.SignupRequest{
		Username: "alice", Email: "a@example.com", Password: "secret",
	}); err != nil {
		t.Fatalf("Signup: %v", err)
	}
	user, _ := repo.GetUserByUsername(ctx, "alice")
	if len(user.Roles) != 1 || user.Roles[0] != "user" {
		t.Fatalf("roles = %v, want [user]", user.Roles)
	}

	if err := service.Signup(ctx, &models.SignupRequest{
		Username: "alice", Email: "other@example.com", Password: "secret",
	}); !errors.Is(err, ErrUserExists) {
		t.Fatalf("duplicate: want ErrUserExists, got %v", err)
	}
}

func TestSigninChecksPasswordAndStoresRefreshHash(t *testing.T) {
	service, repo := newTestService(t)
	seedUser(t, service, repo, "alice", "correct-pass")
	ctx := context.Background()

	if _, err := service.Signin(ctx, &models.SigninRequest{Username: "alice", Password: "wrong"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: want ErrInvalidCredentials, got %v", err)
	}
	if _, err := service.Signin(ctx, &models.SigninRequest{Username: "ghost", Password: "x"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: want ErrInvalidCredentials, got %v", err)
	}

	resp, err := service.Signin(ctx, &models.SigninRequest{Username: "alice", Password: "correct-pass"})
	if err != nil {
		t.Fatalf("Signin: %v", err)
	}
	if _, err := service.tokens.ParseAccess(resp.AccessToken); err != nil {
		t.Fatalf("issued access token does not parse: %v", err)
	}
	if _, ok := repo.refresh[token.HashRefresh(resp.RefreshToken)]; !ok {
		t.Fatal("refresh token must be stored as SHA-256 hash")
	}
}

func TestRefreshRotatesAndRejectsReuse(t *testing.T) {
	service, repo := newTestService(t)
	seedUser(t, service, repo, "alice", "correct-pass")
	ctx := context.Background()

	first, err := service.Signin(ctx, &models.SigninRequest{Username: "alice", Password: "correct-pass"})
	if err != nil {
		t.Fatalf("Signin: %v", err)
	}

	second, err := service.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Fatal("refresh must rotate the token")
	}
	if _, ok := repo.refresh[token.HashRefresh(first.RefreshToken)]; ok {
		t.Fatal("previous refresh token must be revoked")
	}
	if _, err := service.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("reused token: want ErrInvalidRefreshToken, got %v", err)
	}
	if _, err := service.Refresh(ctx, "unknown"); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("unknown token: want ErrInvalidRefreshToken, got %v", err)
	}
}

func TestChangePasswordRevokesRefreshTokens(t *testing.T) {
	service, repo := newTestService(t)
	seedUser(t, service, repo, "alice", "correct-pass")
	ctx := context.Background()

	resp, err := service.Signin(ctx, &models.SigninRequest{Username: "alice", Password: "correct-pass"})
	if err != nil {
		t.Fatalf("Signin: %v", err)
	}
	if err := service.ChangePassword(ctx, 1, "wrong", "new-pass"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong current password: want ErrInvalidCredentials, got %v", err)
	}

	if err := service.ChangePassword(ctx, 1, "correct-pass", "new-pass"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if len(repo.refresh) != 0 {
		t.Fatal("change-password must revoke every refresh token")
	}
	if _, err := service.Refresh(ctx, resp.RefreshToken); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("old refresh: want ErrInvalidRefreshToken, got %v", err)
	}
	if _, err := service.Signin(ctx, &models.SigninRequest{Username: "alice", Password: "correct-pass"}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password must stop working, got %v", err)
	}
}
