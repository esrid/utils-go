// Package session provides opaque, server-stored cookie sessions for a small
// HTTPS web app. Never store bearer tokens, passwords or user data in cookies.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const CookieName = "__Host-session"

var ErrNoSession = errors.New("session: no valid session")

type Manager struct {
	store Store
	ttl   time.Duration
}

func New(store Store, ttl time.Duration) (*Manager, error) {
	if store == nil || ttl < time.Second || ttl > 30*24*time.Hour {
		return nil, errors.New("session: invalid store or ttl")
	}
	return &Manager{store: store, ttl: ttl}, nil
}

// Issue creates a NEW cryptographically random session after authentication.
// It sets a Secure, HttpOnly, SameSite=Lax, host-only cookie.
// Do not use a previous untrusted session ID on login.
func (m *Manager) Issue(ctx context.Context, w http.ResponseWriter, userID string) error {
	if userID == "" {
		return errors.New("session: user ID required")
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return fmt.Errorf("session: generate token: %w", err)
	}
	digest := sha256.Sum256(token[:])
	expires := time.Now().Add(m.ttl)
	if err := m.store.Put(ctx, digest, Record{UserID: userID, ExpiresAt: expires}); err != nil {
		return fmt.Errorf("session: store token: %w", err)
	}
	maxAge := int((m.ttl + time.Second - 1) / time.Second)
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: base64.RawURLEncoding.EncodeToString(token[:]),
		Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Expires: expires, MaxAge: maxAge,
	})
	return nil
}

// Read validates the session cookie against server-side state and expiry.
func (m *Manager) Read(ctx context.Context, r *http.Request) (Record, error) {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return Record{}, ErrNoSession
	}
	token, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(token) != 32 {
		return Record{}, ErrNoSession
	}
	digest := sha256.Sum256(token)
	record, found, err := m.store.Get(ctx, digest)
	if err != nil {
		return Record{}, err
	}
	if !found || record.UserID == "" || !time.Now().Before(record.ExpiresAt) {
		return Record{}, ErrNoSession
	}
	return record, nil
}

// Revoke invalidates the presented session and clears the browser cookie.
// Call on logout. The cookie is cleared even if the session no longer exists.
func (m *Manager) Revoke(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	defer ClearCookie(w)
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return nil
	}
	token, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(token) != 32 {
		return nil
	}
	return m.store.Delete(ctx, sha256.Sum256(token))
}

// Replace revokes the existing browser cookie before issuing a new session.
// Use on login/account privilege changes; it is a rotation rather than renewal.
func (m *Manager) Replace(ctx context.Context, w http.ResponseWriter, r *http.Request, userID string) error {
	if err := m.Revoke(ctx, w, r); err != nil {
		return err
	}
	return m.Issue(ctx, w, userID)
}

func ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
}
