package handler

import (
	"net/http"

	"github.com/nikitsinviktar/web_service/lab5/internal/httpx"
	"github.com/nikitsinviktar/web_service/lab5/internal/middleware"
)

type BoardHandler struct{}

func NewBoardHandler() *BoardHandler {
	return &BoardHandler{}
}

func (h *BoardHandler) RegisterRoutes(mux *http.ServeMux, authMW, adminMW Middleware) {
	mux.HandleFunc("GET /api/test/all", h.AllAccess)
	mux.Handle("GET /api/test/user", authMW(http.HandlerFunc(h.UserBoard)))
	mux.Handle("GET /api/test/admin", adminMW(http.HandlerFunc(h.AdminBoard)))
}

func (h *BoardHandler) AllAccess(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "Test info lab5."})
}

func (h *BoardHandler) UserBoard(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFrom(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "TOKEN_INVALID", "unauthorized")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{
		"message":  "Test User lab5.",
		"username": claims.Username,
	})
}

func (h *BoardHandler) AdminBoard(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "Test Admin lab5."})
}
