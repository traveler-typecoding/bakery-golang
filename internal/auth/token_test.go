package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var testSecret = []byte("test-secret-that-is-at-least-32-bytes!!")

func TestTokenRoundTrip(t *testing.T) {
	m := NewTokenManager(testSecret, 15*time.Minute)
	now := time.Now()

	token, exp, err := m.Issue(42, 7, Grants{
		Roles:       []string{"cashier", "manager"},
		Permissions: []string{"outlets.read"},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := exp.Sub(now); got != 15*time.Minute {
		t.Errorf("expiry = %v after now, want 15m", got)
	}

	claims, err := m.Parse(token)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if id, _ := claims.UserID(); id != 42 {
		t.Errorf("user id = %d, want 42", id)
	}
	if claims.SessionID != 7 {
		t.Errorf("session id = %d, want 7", claims.SessionID)
	}
	if len(claims.Roles) != 2 || claims.Roles[0] != "cashier" || claims.Roles[1] != "manager" {
		t.Errorf("roles = %v", claims.Roles)
	}
	if len(claims.Permissions) != 1 || claims.Permissions[0] != "outlets.read" {
		t.Errorf("permissions = %v", claims.Permissions)
	}
}

func TestTokenRejected(t *testing.T) {
	m := NewTokenManager(testSecret, 15*time.Minute)

	expired, _, _ := m.Issue(1, 1, Grants{}, time.Now().Add(-time.Hour))
	otherKey, _, _ := NewTokenManager([]byte("another-secret-that-is-32-bytes-long!"), time.Minute).Issue(1, 1, Grants{}, time.Now())
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{
		Issuer: tokenIssuer, Subject: "1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	noExpiry, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer: tokenIssuer, Subject: "1",
	}).SignedString(testSecret)

	for name, token := range map[string]string{
		"expired":     expired,
		"wrong key":   otherKey,
		"alg none":    none,
		"no expiry":   noExpiry,
		"not a token": "abc.def.ghi",
	} {
		if _, err := m.Parse(token); err == nil {
			t.Errorf("%s: Parse accepted the token", name)
		}
	}
}

func TestRefreshTokenHash(t *testing.T) {
	token, hash := newRefreshToken()
	if token == "" || hash == token {
		t.Fatalf("token %q, hash %q", token, hash)
	}
	if hashRefreshToken(token) != hash {
		t.Error("hash is not stable")
	}
	if other, _ := newRefreshToken(); other == token {
		t.Error("two refresh tokens are equal")
	}
}
