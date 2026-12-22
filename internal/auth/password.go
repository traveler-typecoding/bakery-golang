package auth

import (
	"fmt"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// bcryptCost 12 takes roughly 250 ms per hash: slow for attackers, fine for logins.
const bcryptCost = 12

// Password length rules, shared by cmd/seed and the admin API.
const (
	MinPasswordLen = 8  // characters
	MaxPasswordLen = 72 // bytes: bcrypt's limit
)

// ValidatePassword checks the length rules. The error message can be shown
// to the user.
func ValidatePassword(password string) error {
	if utf8.RuneCountInString(password) < MinPasswordLen {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLen)
	}
	if len(password) > MaxPasswordLen {
		return fmt.Errorf("password must be at most %d bytes", MaxPasswordLen)
	}
	return nil
}

// HashPassword returns a bcrypt hash for auth.users.password_hash.
// bcrypt rejects passwords longer than 72 bytes.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func checkPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// dummyHash is compared against when the username doesn't exist, so a wrong
// username takes as long as a wrong password and doesn't reveal which users exist.
// Computed on first use.
var dummyHash = sync.OnceValue(func() string {
	h, err := bcrypt.GenerateFromPassword([]byte("dummy password for timing"), bcryptCost)
	if err != nil {
		panic(err)
	}
	return string(h)
})
