// Package auth protects the panel with a single administrator password.
//
// RasPiMen controls the whole machine, so a login is equivalent to root access.
// The first password can only be set with a one-time setup code that is visible
// to someone who already has a shell on the Pi.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	SessionTTL     = 14 * 24 * time.Hour
	minPassword    = 10
	maxPassword    = 72 // bcrypt limit, in bytes
	maxFailures    = 5
	failureWindow  = 10 * time.Minute
	globalFailures = 50
)

var (
	ErrSetupDone    = errors.New("the administrator password is already set")
	ErrSetupNeeded  = errors.New("the administrator password is not set yet")
	ErrBadSetupCode = errors.New("wrong setup code")
	ErrBadPassword  = errors.New("wrong password")
	ErrWeakPassword = fmt.Errorf("password must be %d to %d bytes long", minPassword, maxPassword)
	ErrRateLimited  = errors.New("too many failed attempts, try again later")
)

type state struct {
	PasswordHash string               `json:"passwordHash,omitempty"`
	SetupCode    string               `json:"setupCode,omitempty"`
	Sessions     map[string]time.Time `json:"sessions,omitempty"`
}

type liveSession struct {
	ctx    context.Context
	cancel context.CancelFunc
}

// Manager stores credentials and sessions. Session tokens are kept only as
// SHA-256 hashes, so a leaked state file does not grant access.
type Manager struct {
	mu       sync.Mutex
	path     string
	st       state
	live     map[string]liveSession
	failures map[string][]time.Time
	now      func() time.Time
	cost     int
}

// Open loads the state file, creating a setup code on first use.
func Open(dir string) (*Manager, error) {
	m := &Manager{
		path:     filepath.Join(dir, "auth.json"),
		live:     map[string]liveSession{},
		failures: map[string][]time.Time{},
		now:      time.Now,
		cost:     12,
	}
	raw, err := os.ReadFile(m.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &m.st); err != nil {
			return nil, fmt.Errorf("%s is damaged: %w", m.path, err)
		}
	}
	if m.st.Sessions == nil {
		m.st.Sessions = map[string]time.Time{}
	}
	if m.st.PasswordHash == "" && m.st.SetupCode == "" {
		m.st.SetupCode = newSetupCode()
		if err := m.save(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func newSetupCode() string {
	s := rand.Text() // 26 base32 characters, 130 bits
	return s[:4] + "-" + s[4:8] + "-" + s[8:12]
}

func (m *Manager) save() error {
	raw, err := json.MarshalIndent(m.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.path)
}

// SetupCode returns the pending one-time code, or "" when setup is complete.
func (m *Manager) SetupCode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st.SetupCode
}

func (m *Manager) SetupRequired() bool { return m.SetupCode() != "" }

// Setup sets the first password and opens a session.
func (m *Manager) Setup(client, code, password string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.SetupCode == "" {
		return "", ErrSetupDone
	}
	if m.limited(client) {
		return "", ErrRateLimited
	}
	given := strings.ToUpper(strings.TrimSpace(code))
	if subtle.ConstantTimeCompare([]byte(given), []byte(m.st.SetupCode)) != 1 {
		m.fail(client)
		return "", ErrBadSetupCode
	}
	if err := m.setPassword(password); err != nil {
		return "", err
	}
	return m.newSession()
}

// Login checks the password and opens a session.
func (m *Manager) Login(client, password string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.PasswordHash == "" {
		return "", ErrSetupNeeded
	}
	if m.limited(client) {
		return "", ErrRateLimited
	}
	if bcrypt.CompareHashAndPassword([]byte(m.st.PasswordHash), []byte(password)) != nil {
		m.fail(client)
		return "", ErrBadPassword
	}
	delete(m.failures, client)
	return m.newSession()
}

// ChangePassword replaces the password and ends every existing session.
func (m *Manager) ChangePassword(client, current, next string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.limited(client) {
		return "", ErrRateLimited
	}
	if bcrypt.CompareHashAndPassword([]byte(m.st.PasswordHash), []byte(current)) != nil {
		m.fail(client)
		return "", ErrBadPassword
	}
	if err := m.setPassword(next); err != nil {
		return "", err
	}
	return m.newSession()
}

// Reset removes the password and all sessions and creates a new setup code.
func (m *Manager) Reset() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropSessions()
	m.st.PasswordHash = ""
	m.st.SetupCode = newSetupCode()
	return m.st.SetupCode, m.save()
}

func (m *Manager) setPassword(password string) error {
	if len(password) < minPassword || len(password) > maxPassword {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), m.cost)
	if err != nil {
		return err
	}
	m.dropSessions()
	m.st.PasswordHash = string(hash)
	m.st.SetupCode = ""
	return m.save()
}

func (m *Manager) dropSessions() {
	for _, s := range m.live {
		s.cancel()
	}
	m.live = map[string]liveSession{}
	m.st.Sessions = map[string]time.Time{}
}

func (m *Manager) newSession() (string, error) {
	token := rand.Text() + rand.Text()
	now := m.now()
	for k, exp := range m.st.Sessions {
		if now.After(exp) {
			m.end(k)
		}
	}
	m.st.Sessions[hashToken(token)] = now.Add(SessionTTL)
	return token, m.save()
}

func (m *Manager) end(key string) {
	delete(m.st.Sessions, key)
	if s, ok := m.live[key]; ok {
		s.cancel()
		delete(m.live, key)
	}
}

// Session returns a context that ends when the session is revoked. Streams and
// terminals attach to it so that logging out also closes them.
func (m *Manager) Session(token string) (context.Context, bool) {
	if token == "" {
		return nil, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := hashToken(token)
	exp, ok := m.st.Sessions[key]
	if !ok {
		return nil, false
	}
	if m.now().After(exp) {
		m.end(key)
		return nil, false
	}
	s, ok := m.live[key]
	if !ok {
		s.ctx, s.cancel = context.WithCancel(context.Background())
		m.live[key] = s
	}
	return s.ctx, true
}

func (m *Manager) Logout(token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.end(hashToken(token))
	return m.save()
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) limited(client string) bool {
	cutoff := m.now().Add(-failureWindow)
	total := 0
	for c, times := range m.failures {
		kept := times[:0]
		for _, t := range times {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(m.failures, c)
			continue
		}
		m.failures[c] = kept
		total += len(kept)
	}
	return len(m.failures[client]) >= maxFailures || total >= globalFailures
}

func (m *Manager) fail(client string) {
	m.failures[client] = append(m.failures[client], m.now())
}
