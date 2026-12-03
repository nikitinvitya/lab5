package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/repository"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

var (
	ErrInvalidCredentials  = errors.New("invalid username or password")
	ErrInvalidRefreshToken = errors.New("invalid or expired refresh token")
	ErrInvalidRole         = errors.New("role does not exist")
	ErrValidation          = errors.New("validation failed")
	ErrUserExists          = errors.New("username or email already in use")
)

var allowedRoles = map[string]struct{}{
	"user":  {},
	"admin": {},
}

type Repository interface {
	CreateUser(ctx context.Context, username, email, passwordHash string, roles []string) (*models.User, error)
	GetUserByUsername(ctx context.Context, username string) (*models.User, error)
	GetUserByID(ctx context.Context, id int64) (*models.User, error)
	UpdatePassword(ctx context.Context, id int64, passwordHash string) error
	ReplaceRefreshToken(ctx context.Context, userID int64, tokenHash string, expiresAt time.Time) error
	GetRefreshToken(ctx context.Context, tokenHash string) (*models.RefreshToken, error)
	DeleteRefreshToken(ctx context.Context, tokenHash string) error
	DeleteRefreshTokensByUserID(ctx context.Context, userID int64) error
}

type AuthService struct {
	repo   Repository
	tokens *token.Manager
}

func NewAuthService(repo Repository, tokens *token.Manager) *AuthService {
	return &AuthService{repo: repo, tokens: tokens}
}

func (s *AuthService) Signup(ctx context.Context, dto *models.SignupRequest) error {
	if dto.Username == "" || dto.Email == "" || dto.Password == "" {
		return fmt.Errorf("%w: username, email and password are required", ErrValidation)
	}

	roles := dto.Roles
	if len(roles) == 0 {
		roles = []string{"user"}
	}
	if err := validateRoles(roles); err != nil {
		return err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(dto.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if _, err := s.repo.CreateUser(ctx, dto.Username, dto.Email, string(hash), roles); err != nil {
		if errors.Is(err, repository.ErrUserExists) {
			return ErrUserExists
		}
		return err
	}
	return nil
}

func (s *AuthService) Signin(ctx context.Context, dto *models.SigninRequest) (*models.AuthResponse, error) {
	user, err := s.repo.GetUserByUsername(ctx, dto.Username)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(dto.Password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	return s.issueTokenPair(ctx, user)
}

func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (*models.AuthResponse, error) {
	if refreshToken == "" {
		return nil, ErrInvalidRefreshToken
	}

	stored, err := s.repo.GetRefreshToken(ctx, token.HashRefresh(refreshToken))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrInvalidRefreshToken
		}
		return nil, err
	}

	if time.Now().After(stored.ExpiresAt) {
		_ = s.repo.DeleteRefreshToken(ctx, stored.TokenHash)
		return nil, ErrInvalidRefreshToken
	}

	user, err := s.repo.GetUserByID(ctx, stored.UserID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrInvalidRefreshToken
		}
		return nil, err
	}

	return s.issueTokenPair(ctx, user)
}

func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	return s.repo.DeleteRefreshToken(ctx, token.HashRefresh(refreshToken))
}

func (s *AuthService) ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error {
	if newPassword == "" {
		return fmt.Errorf("%w: new password cannot be empty", ErrValidation)
	}

	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrInvalidCredentials
		}
		return err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(currentPassword)); err != nil {
		return ErrInvalidCredentials
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := s.repo.UpdatePassword(ctx, userID, string(hash)); err != nil {
		return err
	}

	return s.repo.DeleteRefreshTokensByUserID(ctx, userID)
}

func (s *AuthService) issueTokenPair(ctx context.Context, user *models.User) (*models.AuthResponse, error) {
	accessToken, err := s.tokens.GenerateAccess(user)
	if err != nil {
		return nil, err
	}

	refreshToken, err := s.tokens.GenerateRefresh()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().Add(s.tokens.RefreshTTL())
	if err := s.repo.ReplaceRefreshToken(ctx, user.ID, token.HashRefresh(refreshToken), expiresAt); err != nil {
		return nil, err
	}

	return &models.AuthResponse{
		ID:           user.ID,
		Username:     user.Username,
		Email:        user.Email,
		Roles:        user.Roles,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}, nil
}

func validateRoles(roles []string) error {
	for _, role := range roles {
		if _, ok := allowedRoles[role]; !ok {
			return fmt.Errorf("%w: %s", ErrInvalidRole, role)
		}
	}
	return nil
}
