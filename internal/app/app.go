// Package app assembles the HTTP router from application dependencies so the
// same wiring is used by the server binary and by the test suites.
package app

import (
	"net/http"

	"github.com/nikitsinviktar/web_service/lab5/internal/handler"
	"github.com/nikitsinviktar/web_service/lab5/internal/httpx"
	"github.com/nikitsinviktar/web_service/lab5/internal/middleware"
	"github.com/nikitsinviktar/web_service/lab5/internal/monitoring"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

// Dependencies carries the wired collaborators of the router.
type Dependencies struct {
	Auth     handler.AuthService
	Pinger   handler.Pinger
	Tokens   *token.Manager
	Revision string
	Metrics  *monitoring.Metrics
}

// NewRouter builds the full route table wrapped with the metrics middleware.
func NewRouter(deps Dependencies) http.Handler {
	mux := http.NewServeMux()

	metrics := deps.Metrics
	if metrics == nil {
		metrics = monitoring.New()
	}

	authMW := middleware.RequireAuth(deps.Tokens)
	adminMW := middleware.RequireRole(deps.Tokens, "admin")

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "lab 5"})
	})
	handler.NewAuthHandler(deps.Auth).RegisterRoutes(mux, authMW)
	handler.NewBoardHandler().RegisterRoutes(mux, authMW, adminMW)
	handler.NewHealthHandler(deps.Pinger, deps.Revision).RegisterRoutes(mux)
	mux.Handle("GET /metrics", metrics.Handler())

	return metrics.Middleware(mux)
}
