package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// Authenticator will handle password verification and related state.
type Authenticator struct {
	passwordHash string

	// bcrypt is slow on purpose, and every transfer logs in. The last password
	// that passed is remembered, so only new or wrong ones pay for it.
	key  []byte
	mu   sync.RWMutex
	good []byte
}

// New creates an authenticator with a hashed password.
func New(hash string) *Authenticator {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails
	return &Authenticator{passwordHash: hash, key: key}
}

// Authenticate validates the provided password against the stored bcrypt hash.
func (a *Authenticator) Authenticate(password string) bool {
	if a.passwordHash == "" {
		return false
	}
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(password))
	sum := mac.Sum(nil)
	a.mu.RLock()
	known := hmac.Equal(sum, a.good)
	a.mu.RUnlock()
	if known {
		return true
	}
	if bcrypt.CompareHashAndPassword([]byte(a.passwordHash), []byte(password)) != nil {
		return false
	}
	a.mu.Lock()
	a.good = sum
	a.mu.Unlock()
	return true
}

// HashPassword provides a helper to generate a bcrypt hash for configuration or tests.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}
