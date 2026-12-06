package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/nikitsinviktar/web_service/lab5/internal/httpx"
	"github.com/nikitsinviktar/web_service/lab5/internal/middleware"
	"github.com/nikitsinviktar/web_service/lab5/internal/models"
	"github.com/nikitsinviktar/web_service/lab5/internal/service"
)

type AuthService interface {
	Signup(ctx context.Context, dto *models.SignupRequest) error
	Signin(ctx context.Context, dto *models.SigninRequest) (*models.AuthResponse, error)
	Refresh(ctx context.Context, refreshToken string) (*models.AuthResponse, error)
	Logout(ctx context.Context, refreshToken string) error
	ChangePassword(ctx context.Context, userID int64, currentPassword, newPassword string) error
}

type AuthHandler struct {
	service AuthService
}

func NewAuthHandler(service AuthService) *AuthHandler {
	return &AuthHandler{service: service}
}

func (h *AuthHandler) RegisterRoutes(mux *http.ServeMux, authMW Middleware) {
	mux.HandleFunc("POST /api/auth/signup", h.Signup)
	mux.HandleFunc("POST /api/auth/signin", h.Signin)
	mux.HandleFunc("POST /api/auth/refresh", h.Refresh)
	mux.HandleFunc("POST /api/auth/logout", h.Logout)
	mux.Handle("POST /api/auth/change-password", authMW(http.HandlerFunc(h.ChangePassword)))
}

func (h *AuthHandler) Signup(w http.ResponseWriter, r *http.Request) {
	var dto models.SignupRequest
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON")
		return
	}

	if err := h.service.Signup(r.Context(), &dto); err != nil {
		switch {
		case errors.Is(err, service.ErrValidation):
			httpx.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		case errors.Is(err, service.ErrInvalidRole):
			httpx.WriteError(w, http.StatusBadRequest, "INVALID_ROLE", err.Error())
		case errors.Is(err, service.ErrUserExists):
			httpx.WriteError(w, http.StatusConflict, "USER_EXISTS", "username or email already in use")
		default:
			httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"message": "User registered successfully!"})
}

func (h *AuthHandler) Signin(w http.ResponseWriter, r *http.Request) {
	var dto models.SigninRequest
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON")
		return
	}

	resp, err := h.service.Signin(r.Context(), &dto)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCredentials) {
			httpx.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", err.Error())
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var dto models.RefreshRequest
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON")
		return
	}

	resp, err := h.service.Refresh(r.Context(), dto.RefreshToken)
	if err != nil {
		if errors.Is(err, service.ErrInvalidRefreshToken) {
			httpx.WriteError(w, http.StatusUnauthorized, "INVALID_REFRESH_TOKEN", "refresh token is invalid, used or expired")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, resp)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var dto models.LogoutRequest
	_ = json.NewDecoder(r.Body).Decode(&dto)

	if err := h.service.Logout(r.Context(), dto.RefreshToken); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "Logged out successfully!"})
}

func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFrom(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "TOKEN_INVALID", "unauthorized")
		return
	}

	var dto models.ChangePasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON")
		return
	}

	if err := h.service.ChangePassword(r.Context(), claims.UserID, dto.CurrentPassword, dto.NewPassword); err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidCredentials):
			httpx.WriteError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", err.Error())
		case errors.Is(err, service.ErrValidation):
			httpx.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		default:
			httpx.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
		}
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "Password changed successfully!"})
}
