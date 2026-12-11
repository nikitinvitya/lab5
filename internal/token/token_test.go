package token

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/nikitsinviktar/web_service/lab5/internal/models"
)

const (
	secret  = "test-secret"
	testTTL = 15 * time.Minute
)

func newManager() *Manager {
	return NewManager(secret, testTTL, 7*24*time.Hour)
}

func testUser() *models.User {
	return &models.User{ID: 42, Username: "alice", Roles: []string{"user", "admin"}}
}

func TestGenerateAccessProducesValidHS256JWT(t *testing.T) {
	raw, err := newManager().GenerateAccess(testUser())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	claims := &AccessClaims{}
	parsed, err := jwt.ParseWithClaims(raw, claims, func(tok *jwt.Token) (any, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		t.Fatalf("token does not parse: %v", err)
	}
	if !parsed.Valid {
		t.Fatal("token is not valid")
	}

	if claims.UserID != 42 {
		t.Errorf("user_id = %d, want 42", claims.UserID)
	}
	if claims.Username != "alice" {
		t.Errorf("username = %q, want alice", claims.Username)
	}
	if claims.Type != TokenTypeAccess {
		t.Errorf("type = %q, want access", claims.Type)
	}
	if got := claims.Subject; got != "42" {
		t.Errorf("sub = %q, want 42", got)
	}
	if len(claims.Roles) != 2 || claims.Roles[0] != "user" || claims.Roles[1] != "admin" {
		t.Errorf("roles = %v, want [user admin]", claims.Roles)
	}

	expiry := claims.ExpiresAt.Time
	issued := claims.IssuedAt.Time
	if got := expiry.Sub(issued); got != testTTL {
		t.Errorf("exp-iat = %s, want %s", got, testTTL)
	}
	if time.Until(expiry) <= testTTL-time.Minute {
		t.Errorf("exp is not in the future: %s", expiry)
	}
}

func TestParseAccessRoundTrip(t *testing.T) {
	manager := newManager()
	raw, err := manager.GenerateAccess(testUser())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	claims, err := manager.ParseAccess(raw)
	if err != nil {
		t.Fatalf("ParseAccess: %v", err)
	}
	if claims.UserID != 42 || claims.Username != "alice" || claims.Type != TokenTypeAccess {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestParseAccessRejectsExpiredToken(t *testing.T) {
	expired := NewManager(secret, -time.Second, time.Hour)
	raw, err := expired.GenerateAccess(testUser())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	if _, err := newManager().ParseAccess(raw); !errors.Is(err, ErrTokenExpired) {
		t.Fatalf("err = %v, want ErrTokenExpired", err)
	}
}

func TestParseAccessRejectsForeignSecret(t *testing.T) {
	raw, err := NewManager("another-secret", testTTL, time.Hour).GenerateAccess(testUser())
	if err != nil {
		t.Fatalf("GenerateAccess: %v", err)
	}

	if _, err := newManager().ParseAccess(raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestParseAccessRejectsOtherSigningMethod(t *testing.T) {
	claims := AccessClaims{
		UserID: 1, Username: "alice", Roles: []string{"user"}, Type: TokenTypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(testTTL))},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS384, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	if _, err := newManager().ParseAccess(raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken for non-HS256 token", err)
	}
}

func TestParseAccessRejectsGarbageAndRefreshToken(t *testing.T) {
	manager := newManager()

	for _, raw := range []string{"", "not-a-jwt", "a.b.c"} {
		if _, err := manager.ParseAccess(raw); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("ParseAccess(%q) = %v, want ErrInvalidToken", raw, err)
		}
	}

	refreshClaims := AccessClaims{
		UserID: 1, Username: "alice", Roles: []string{"user"}, Type: "refresh",
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(testTTL))},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := manager.ParseAccess(raw); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("refresh token accepted as access: %v", err)
	}
}

func TestGenerateRefreshIsRandomHex(t *testing.T) {
	manager := newManager()

	first, err := manager.GenerateRefresh()
	if err != nil {
		t.Fatalf("GenerateRefresh: %v", err)
	}
	second, err := manager.GenerateRefresh()
	if err != nil {
		t.Fatalf("GenerateRefresh: %v", err)
	}

	if first == second {
		t.Fatal("two refresh tokens are identical")
	}
	if len(first) != 64 {
		t.Fatalf("refresh length = %d, want 64", len(first))
	}
	if _, err := hex.DecodeString(first); err != nil {
		t.Fatalf("refresh token is not hex: %v", err)
	}
}

func TestHashRefreshMatchesSHA256(t *testing.T) {
	raw := strings.Repeat("ab", 32)
	want := sha256.Sum256([]byte(raw))

	if got := HashRefresh(raw); got != hex.EncodeToString(want[:]) {
		t.Errorf("HashRefresh = %s, want sha256 hex", got)
	}
	if HashRefresh(raw) != HashRefresh(raw) {
		t.Error("hash is not deterministic")
	}
	if HashRefresh(raw) == HashRefresh(strings.Repeat("ac", 32)) {
		t.Error("different inputs produced the same hash")
	}
	if HashRefresh(raw) == raw {
		t.Error("raw refresh value is stored as is")
	}
}

func TestRefreshTTLIsExposed(t *testing.T) {
	if got := NewManager(secret, testTTL, 7*24*time.Hour).RefreshTTL(); got != 7*24*time.Hour {
		t.Errorf("RefreshTTL = %s, want 168h", got)
	}
}
