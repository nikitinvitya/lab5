package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/config"
	"github.com/nikitsinviktar/web_service/lab5/internal/database"
	"github.com/nikitsinviktar/web_service/lab5/internal/handler"
	"github.com/nikitsinviktar/web_service/lab5/internal/httpx"
	"github.com/nikitsinviktar/web_service/lab5/internal/middleware"
	"github.com/nikitsinviktar/web_service/lab5/internal/monitoring"
	"github.com/nikitsinviktar/web_service/lab5/internal/repository"
	"github.com/nikitsinviktar/web_service/lab5/internal/service"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

func main() {
	cfg := config.Load()

	db, err := database.NewPostgres(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database connection error: %v", err)
	}
	defer db.Close()
	log.Println("connection to PostgreSQL successfully established")

	if err := repository.Migrate(db); err != nil {
		log.Fatalf("database migration error: %v", err)
	}
	if err := repository.SeedRoles(db); err != nil {
		log.Fatalf("roles seed error: %v", err)
	}
	log.Println("database schema and roles are ready")

	tokens := token.NewManager(cfg.JWTSecret, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	repo := repository.New(db)

	authService := service.NewAuthService(repo, tokens)

	authHandler := handler.NewAuthHandler(authService)
	boardHandler := handler.NewBoardHandler()

	metrics := monitoring.New()
	metrics.SetRevision(cfg.AppRevision)

	healthHandler := handler.NewHealthHandler(db, cfg.AppRevision)

	authMW := middleware.RequireAuth(tokens)
	adminMW := middleware.RequireRole(tokens, "admin")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "lab 5"})
	})
	authHandler.RegisterRoutes(mux, authMW)
	boardHandler.RegisterRoutes(mux, authMW, adminMW)
	healthHandler.RegisterRoutes(mux, metrics)

	// Мониторинг оборачивает всё приложение: каждый запрос попадает в счётчики.
	app := metrics.Middleware(mux)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
	}

	stopped := make(chan struct{})
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig

		log.Println("shutdown: signal received, draining connections")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("graceful shutdown failed: %v", err)
		}
		close(stopped)
	}()

	log.Printf("server listening on http://localhost%s (revision %q)", srv.Addr, cfg.AppRevision)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("listen: %v", err)
	}
	<-stopped
	log.Println("server stopped")
}
