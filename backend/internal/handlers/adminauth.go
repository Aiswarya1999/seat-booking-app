// adminauth.go: admin login and the guard that protects the admin endpoints.
//
// How it works:
//   1. POST /api/admin/login with the password.
//   2. The DATABASE checks it against the bcrypt hash in admin_master:
//        password_hash = crypt(entered_password, password_hash)
//   3. If correct, the server makes a random token and remembers it (in memory, 8 hours).
//   4. Every other /api/admin/* call must send that token in the X-Admin-Token header.
//
// Tokens live in memory, so restarting the backend logs the admin out. That is fine here.
package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"
)

const adminSessionLifetime = 8 * time.Hour

type loginReq struct {
	Password string `json:"password"`
}

// POST /api/admin/login
func (a *API) AdminLogin(w http.ResponseWriter, r *http.Request) {
	var in loginReq
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Password == "" || len(in.Password) > 200 {
		writeError(w, http.StatusBadRequest, "invalid_password", "Please enter the password")
		return
	}

	// crypt(password, hash) re-hashes the typed password with the stored hash's salt;
	// it matches only if the password is right.
	var ok bool
	err := a.Pool.QueryRow(r.Context(),
		`SELECT password_hash = crypt($1::text, password_hash) FROM admin_master WHERE id = 1`,
		in.Password).Scan(&ok)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid_password", "Incorrect password. Please try again.")
		return
	}

	// Make a random, unguessable token (32 random bytes written as hex)
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		serverError(w, err)
		return
	}
	token := hex.EncodeToString(raw)

	a.mu.Lock()
	if a.tokens == nil {
		a.tokens = map[string]time.Time{}
	}
	now := time.Now()
	for t, exp := range a.tokens { // forget tokens that have expired
		if now.After(exp) {
			delete(a.tokens, t)
		}
	}
	a.tokens[token] = now.Add(adminSessionLifetime)
	a.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// RequireAdmin is middleware: it lets a request through only if it carries a valid token.
func (a *API) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Admin-Token")

		a.mu.Lock()
		exp, found := a.tokens[token]
		if found && time.Now().After(exp) {
			delete(a.tokens, token)
			found = false
		}
		a.mu.Unlock()

		if token == "" || !found {
			writeError(w, http.StatusUnauthorized, "admin_required", "Admin login required")
			return
		}
		next.ServeHTTP(w, r)
	})
}