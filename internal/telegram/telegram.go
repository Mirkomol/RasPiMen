// Package telegram is a small client for the parts of the Telegram Bot API that
// the panel needs.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const retryDelay = 10 * time.Second

var (
	ErrBadToken    = errors.New("telegram rejected the bot token")
	ErrUnreachable = errors.New("cannot reach Telegram")

	tokenPattern = regexp.MustCompile(`^[0-9]{5,20}:[A-Za-z0-9_-]{30,60}$`)
	client       = &http.Client{Timeout: 70 * time.Second} // longer than a long poll
)

// Client is ready to use; tests set Base to a fake server.
type Client struct{ Base string }

type apiError struct {
	code        int
	description string
}

func (e *apiError) Error() string { return fmt.Sprintf("telegram: %d %s", e.code, e.description) }

// IsCode reports whether Telegram refused a request with this code.
func IsCode(err error, code int) bool {
	var e *apiError
	return errors.As(err, &e) && e.code == code
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type Message struct {
	ID   int64 `json:"message_id"`
	From User  `json:"from"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	Text    string   `json:"text"`
	ReplyTo *Message `json:"reply_to_message"`
}

type Press struct {
	ID      string   `json:"id"`
	Data    string   `json:"data"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
}

type Update struct {
	ID      int64    `json:"update_id"`
	Message *Message `json:"message"`
	Press   *Press   `json:"callback_query"`
}

// BotID is the public number of a bot, which stays when its token is replaced.
func BotID(token string) string {
	id, _, _ := strings.Cut(token, ":")
	return id
}

// Check asks Telegram for the user name of the bot.
func (c Client) Check(ctx context.Context, token string) (string, error) {
	if !tokenPattern.MatchString(token) {
		return "", ErrBadToken
	}
	var me User
	if err := c.Call(ctx, token, "getMe", nil, &me); err != nil {
		if IsCode(err, 401) || IsCode(err, 404) {
			return "", ErrBadToken
		}
		slog.Warn("telegram", "error", err)
		return "", ErrUnreachable
	}
	return me.Username, nil
}

func (c Client) Call(ctx context.Context, token, method string, params, into any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.post(ctx, token, method, "application/json", bytes.NewReader(raw), into)
}

func (c Client) post(ctx context.Context, token, method, contentType string, body io.Reader, into any) error {
	base := c.Base
	if base == "" {
		base = "https://api.telegram.org"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/"+method, body)
	if err != nil {
		return errors.New("telegram: invalid request") // the original error contains the token
	}
	req.Header.Set("Content-Type", contentType)
	res, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // without the address, which contains the token
		}
		return fmt.Errorf("telegram: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		OK          bool
		Result      json.RawMessage
		ErrorCode   int `json:"error_code"`
		Description string
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&out); err != nil {
		return fmt.Errorf("telegram: %s: %w", res.Status, err)
	}
	if !out.OK {
		return &apiError{out.ErrorCode, out.Description}
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(out.Result, into)
}

// Fault names a polling error for the interface.
func Fault(err error) string {
	switch {
	case err == nil:
		return ""
	case IsCode(err, 401), IsCode(err, 404):
		return "bad_token"
	case IsCode(err, 409):
		return "conflict" // another program reads the messages of this bot
	}
	return "offline"
}

// Poll passes updates to handle until ctx ends. report gets the result of every
// request, nil included.
func (c Client) Poll(ctx context.Context, token string, report func(error), handle func(Update)) {
	var offset int64
	wait := 50
	for ctx.Err() == nil {
		var updates []Update
		err := c.Call(ctx, token, "getUpdates", map[string]any{
			"offset": offset, "timeout": wait, "allowed_updates": []string{"message", "callback_query"},
		}, &updates)
		if ctx.Err() != nil {
			return
		}
		report(err)
		if err != nil {
			wait = 0 // the next answer comes at once, so the error does not stay in the interface
			Sleep(ctx, retryDelay)
			continue
		}
		wait = 50
		for _, u := range updates {
			offset = u.ID + 1
			handle(u)
		}
	}
}

// Limit shortens a text to what fits into one message.
func Limit(s string) string {
	if r := []rune(s); len(r) > 4000 { // Telegram allows 4096
		return string(r[:4000]) + "…"
	}
	return s
}

// Sleep waits for d or until ctx ends.
func Sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
