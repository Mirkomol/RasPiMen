package auth

import (
	"errors"
	"testing"
	"time"
)

const pw = "correct horse"

func open(t *testing.T, dir string) *Manager {
	t.Helper()
	m, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.cost = 4
	return m
}

func TestSetupLoginAndPersistence(t *testing.T) {
	dir := t.TempDir()
	m := open(t, dir)
	if _, err := m.Login("a", pw); !errors.Is(err, ErrSetupNeeded) {
		t.Fatalf("login before setup: %v", err)
	}
	if _, err := m.Setup("a", "nope", pw); !errors.Is(err, ErrBadSetupCode) {
		t.Fatalf("bad code: %v", err)
	}
	code := m.SetupCode()
	if _, err := m.Setup("a", code, "short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("weak password: %v", err)
	}
	token, err := m.Setup("a", code, pw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Setup("a", code, pw); !errors.Is(err, ErrSetupDone) {
		t.Fatalf("second setup: %v", err)
	}
	if _, ok := open(t, dir).Session(token); !ok {
		t.Fatal("session did not survive a restart")
	}
}

func TestRevocationCancelsSessionContext(t *testing.T) {
	m := open(t, t.TempDir())
	token, _ := m.Setup("a", m.SetupCode(), pw)
	ctx, _ := m.Session(token)
	fresh, err := m.ChangePassword("a", pw, "another password")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("old session context still alive after password change")
	}
	if _, ok := m.Session(token); ok {
		t.Fatal("old token still valid")
	}
	if _, ok := m.Session(fresh); !ok {
		t.Fatal("new token not valid")
	}
}

func TestSessionExpiry(t *testing.T) {
	m := open(t, t.TempDir())
	token, _ := m.Setup("a", m.SetupCode(), pw)
	m.now = func() time.Time { return time.Now().Add(SessionTTL + time.Minute) }
	if _, ok := m.Session(token); ok {
		t.Fatal("expired session accepted")
	}
}

func TestRateLimitPerClientAndRecovery(t *testing.T) {
	m := open(t, t.TempDir())
	_, _ = m.Setup("a", m.SetupCode(), pw)
	for range maxFailures {
		_, _ = m.Login("bad", "wrong")
	}
	if _, err := m.Login("bad", pw); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected rate limit, got %v", err)
	}
	if _, err := m.Login("good", pw); err != nil {
		t.Fatalf("other client blocked: %v", err)
	}
	m.now = func() time.Time { return time.Now().Add(failureWindow + time.Second) }
	if _, err := m.Login("bad", pw); err != nil {
		t.Fatalf("limit did not expire: %v", err)
	}
}

func TestTicketWorksOnceAndExpires(t *testing.T) {
	dir := t.TempDir()
	m := open(t, dir)
	secret, err := IssueTicket(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Redeem("a", "wrong"); !errors.Is(err, ErrBadTicket) {
		t.Fatalf("wrong ticket: %v", err)
	}
	token, err := m.Redeem("a", secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Session(token); !ok {
		t.Fatal("no session")
	}
	if _, err := m.Redeem("a", secret); !errors.Is(err, ErrBadTicket) {
		t.Fatalf("second use: %v", err)
	}
	secret, _ = IssueTicket(dir)
	m.now = func() time.Time { return time.Now().Add(ticketTTL + time.Second) }
	if _, err := m.Redeem("a", secret); !errors.Is(err, ErrBadTicket) {
		t.Fatalf("expired ticket: %v", err)
	}
}
