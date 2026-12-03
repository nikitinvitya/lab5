package token

import (
	"testing"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/models"
)

func TestAccessRoundTrip(t *testing.T) {
	manager := NewManager("test-secret", 15*time.Minute, time.Hour)

	raw, err := manager.GenerateAccess(&models.User{ID: 7, Username: "alice", Roles: []string{"user", "admin"}})
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	claims, err := manager.ParseAccess(raw)
	if err != nil {
		t.Fatalf("ParseAccess: %v", err)
	}
	if claims.UserID != 7 || claims.Username != "alice" || claims.Type != TokenTypeAccess {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if len(claims.Roles) != 2 || claims.Roles[1] != "admin" {
		t.Fatalf("unexpected roles: %v", claims.Roles)
	}
}

func TestAccessRejectsExpiredAndForeignSecret(t *testing.T) {
	expired := NewManager("test-secret", -time.Minute, time.Hour)
	raw, err := expired.GenerateAccess(&models.User{ID: 1, Username: "alice"})
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}
	if _, err := expired.ParseAccess(raw); err != ErrTokenExpired {
		t.Fatalf("expired: want ErrTokenExpired, got %v", err)
	}

	fresh := NewManager("test-secret", 15*time.Minute, time.Hour)
	raw, err = fresh.GenerateAccess(&models.User{ID: 1, Username: "alice"})
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}
	other := NewManager("different-secret", 15*time.Minute, time.Hour)
	if _, err := other.ParseAccess(raw); err != ErrInvalidToken {
		t.Fatalf("foreign secret: want ErrInvalidToken, got %v", err)
	}
}

func TestRefreshTokensAreUniqueAndHashed(t *testing.T) {
	manager := NewManager("test-secret", 15*time.Minute, time.Hour)

	first, err := manager.GenerateRefresh()
	if err != nil {
		t.Fatalf("GenerateRefresh: %v", err)
	}
	second, err := manager.GenerateRefresh()
	if err != nil {
		t.Fatalf("GenerateRefresh: %v", err)
	}
	if len(first) != 64 || first == second {
		t.Fatalf("refresh tokens must be unique 64-hex strings, got %q / %q", first, second)
	}

	// SHA-256("abc") — известный вектор, фиксирует формат хранения.
	const vector = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := HashRefresh("abc"); got != vector {
		t.Fatalf("HashRefresh(abc) = %s, want %s", got, vector)
	}
}
