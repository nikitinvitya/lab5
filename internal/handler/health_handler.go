package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/httpx"
)

// Pinger проверяет доступность базы данных.
type Pinger interface {
	PingContext(ctx context.Context) error
}

// HealthHandler отдаёт готовность приложения: /health отвечает 200 только когда
// процесс жив и база отвечает. CI сравнивает заголовок X-App-Revision с SHA коммита.
type HealthHandler struct {
	db       Pinger
	revision string
}

func NewHealthHandler(db Pinger, revision string) *HealthHandler {
	return &HealthHandler{db: db, revision: revision}
}

// RegisterRoutes регистрирует публичные маршруты проверки и мониторинга.
func (h *HealthHandler) RegisterRoutes(mux *http.ServeMux, metrics http.Handler) {
	mux.HandleFunc("GET /health", h.Health)
	mux.Handle("GET /metrics", metrics)
}

func (h *HealthHandler) Health(w http.ResponseWriter, r *http.Request) {
	if h.revision != "" {
		w.Header().Set("X-App-Revision", h.revision)
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	if err := h.db.PingContext(ctx); err != nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
