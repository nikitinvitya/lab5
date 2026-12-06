package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/nikitsinviktar/web_service/lab5/internal/httpx"
	"github.com/nikitsinviktar/web_service/lab5/internal/token"
)

type contextKey string

const claimsKey contextKey = "claims"

func RequireAuth(tokens *token.Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := extractToken(r)
			if raw == "" {
				httpx.WriteError(w, http.StatusUnauthorized, "NO_TOKEN", "no token provided")
				return
			}

			claims, err := tokens.ParseAccess(raw)
			if err != nil {
				if errors.Is(err, token.ErrTokenExpired) {
					httpx.WriteError(w, http.StatusUnauthorized, "TOKEN_EXPIRED", "token expired")
					return
				}
				httpx.WriteError(w, http.StatusUnauthorized, "TOKEN_INVALID", "unauthorized")
				return
			}

			ctx := context.WithValue(r.Context(), claimsKey, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func RequireRole(tokens *token.Manager, role string) func(http.Handler) http.Handler {
	auth := RequireAuth(tokens)

	return func(next http.Handler) http.Handler {
		return auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := ClaimsFrom(r.Context())
			if !ok {
				httpx.WriteError(w, http.StatusUnauthorized, "TOKEN_INVALID", "unauthorized")
				return
			}

			for _, userRole := range claims.Roles {
				if userRole == role {
					next.ServeHTTP(w, r)
					return
				}
			}

			httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "require "+role+" role")
		}))
	}
}

func ClaimsFrom(ctx context.Context) (*token.AccessClaims, bool) {
	claims, ok := ctx.Value(claimsKey).(*token.AccessClaims)
	return claims, ok
}

func extractToken(r *http.Request) string {
	if header := r.Header.Get("Authorization"); header != "" {
		if value, ok := strings.CutPrefix(header, "Bearer "); ok {
			return strings.TrimSpace(value)
		}
	}
	return r.Header.Get("x-access-token")
}
