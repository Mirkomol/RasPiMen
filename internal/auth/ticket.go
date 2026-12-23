package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const ticketTTL = time.Minute

var ErrBadTicket = errors.New("the sign-in ticket is invalid or has expired")

type ticket struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

func ticketPath(dir string) string { return filepath.Join(dir, "ticket.json") }

// IssueTicket creates a one-time sign-in ticket. Only root can write to the data
// directory, so a caller already controls the machine. The desktop app uses this
// to sign in with the user's SSH key instead of a second password.
func IssueTicket(dir string) (string, error) {
	secret := rand.Text()
	raw, err := json.Marshal(ticket{hashToken(secret), time.Now().Add(ticketTTL)})
	if err != nil {
		return "", err
	}
	tmp := ticketPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "", err
	}
	return secret, os.Rename(tmp, ticketPath(dir))
}

// Redeem exchanges a ticket for a session. Each ticket works once.
func (m *Manager) Redeem(client, secret string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.limited(client) {
		return "", ErrRateLimited
	}
	path := ticketPath(filepath.Dir(m.path))
	var t ticket
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &t) != nil || m.now().After(t.Expires) ||
		subtle.ConstantTimeCompare([]byte(hashToken(secret)), []byte(t.Hash)) != 1 {
		m.fail(client)
		return "", ErrBadTicket
	}
	if err := os.Remove(path); err != nil {
		return "", err
	}
	return m.newSession()
}
