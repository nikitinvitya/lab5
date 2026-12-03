package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/httpx"
)

// Pinger is the readiness dependency of /health (*sql.DB implements it).
type Pinger interface {
	PingContext(ctx context.Context) error
}

// HealthHandler reports process readiness, database connectivity and the
// deployed Git revision (X-App-Revision) used by the deploy/rollback checks.
type HealthHandler struct {
	pinger   Pinger
	revision string
}

func NewHealthHandler(pinger Pinger, revision string) *HealthHandler {
	return &HealthHandler{pinger: pinger, revision: revision}
}

func (h *HealthHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", h.Health)
}

func (h *HealthHandler) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	if err := h.pinger.PingContext(ctx); err != nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}

	if h.revision != "" {
		w.Header().Set("X-App-Revision", h.revision)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
