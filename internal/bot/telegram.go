package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type apiError struct {
	code        int
	description string
}

func (e *apiError) Error() string { return fmt.Sprintf("telegram: %d %s", e.code, e.description) }

func isCode(err error, code int) bool {
	var e *apiError
	return errors.As(err, &e) && e.code == code
}

var client = &http.Client{Timeout: 70 * time.Second} // longer than a long poll

func (b *Bot) call(ctx context.Context, token, method string, params, into any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.api+"/bot"+token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return errors.New("telegram: invalid request") // the original error contains the token
	}
	req.Header.Set("Content-Type", "application/json")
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
