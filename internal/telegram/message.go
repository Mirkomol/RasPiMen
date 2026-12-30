package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	maxLog     = 3000 // of the 4096 characters in a message
	maxCaption = 1000 // Telegram allows 1024
)

var colours = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// Button sends Data back to the bot or opens URL.
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data,omitempty"` // at most 64 bytes
	URL  string `json:"url,omitempty"`
}

// Reply is a message: a bold title, text, a log in a block of its own, and
// buttons below it. Keyboard replaces the keys below the text field instead.
type Reply struct {
	Title    string
	Text     string
	Log      string
	Buttons  [][]Button
	Keyboard [][]string
}

type entity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

func units(s string) int { return len(utf16.Encode([]rune(s))) }

// render joins the parts. Formatting goes by position, so nothing in a log or a
// name has to be escaped.
func (r Reply) render() (string, []entity) {
	out, marks := "", []entity{}
	add := func(part, gap, kind string) {
		if part = strings.TrimSpace(part); part == "" {
			return
		}
		if out != "" {
			out += gap
		}
		if kind != "" {
			marks = append(marks, entity{kind, units(out), units(part)})
		}
		out += part
	}
	if strings.TrimSpace(r.Log) == "" {
		add(r.Title, "", "bold")
		add(Limit(r.Text), "\n", "")
		return out, marks
	}
	add(r.Title, "", "bold")
	if t := []rune(r.Text); len(t) > 800 {
		r.Text = string(t[:800]) + "…"
	}
	add(r.Text, "\n", "")
	add(CleanLog(r.Log), "\n\n", "pre")
	return out, marks
}

// CleanLog removes colours and keeps the end of a log, which matters most.
func CleanLog(s string) string {
	s = strings.TrimSpace(colours.ReplaceAllString(s, ""))
	if r := []rune(s); len(r) > maxLog {
		s = "…" + string(r[len(r)-maxLog:])
	}
	return s
}

func (r Reply) markup() map[string]any {
	if r.Keyboard != nil {
		rows := [][]map[string]string{}
		for _, row := range r.Keyboard {
			keys := []map[string]string{}
			for _, k := range row {
				keys = append(keys, map[string]string{"text": k})
			}
			rows = append(rows, keys)
		}
		return map[string]any{"is_persistent": true, "resize_keyboard": true, "keyboard": rows}
	}
	if r.Buttons == nil {
		r.Buttons = [][]Button{}
	}
	return map[string]any{"inline_keyboard": r.Buttons}
}

func (r Reply) params(chat int64) map[string]any {
	text, marks := r.render()
	return map[string]any{"chat_id": chat, "text": text, "entities": marks, "reply_markup": r.markup(), "link_preview_options": map[string]bool{"is_disabled": true}}
}

func (c Client) Send(ctx context.Context, token string, chat int64, r Reply) error {
	return c.Call(ctx, token, "sendMessage", r.params(chat), nil)
}

// Edit changes a message in place, or sends a new one if the old message can no
// longer be changed.
func (c Client) Edit(ctx context.Context, token string, chat, message int64, r Reply) error {
	r.Keyboard = nil
	p := r.params(chat)
	p["message_id"] = message
	err := c.Call(ctx, token, "editMessageText", p, nil)
	if !IsCode(err, 400) {
		return err
	}
	if strings.Contains(err.Error(), "not modified") {
		return nil
	}
	return c.Send(ctx, token, chat, r)
}

// Photo sends a PNG picture, or replaces the picture of a message if message is
// not 0.
func (c Client) Photo(ctx context.Context, token string, chat, message int64, png []byte, r Reply) error {
	caption := r.Text
	if t := []rune(caption); len(t) > maxCaption {
		caption = string(t[:maxCaption])
	}
	markup, err := json.Marshal(r.markup())
	if err != nil {
		return err
	}
	method, file := "sendPhoto", "photo"
	fields := map[string]string{"chat_id": strconv.FormatInt(chat, 10), "reply_markup": string(markup)}
	if message == 0 {
		fields["caption"] = caption
	} else {
		media, err := json.Marshal(map[string]string{"type": "photo", "media": "attach://file", "caption": caption})
		if err != nil {
			return err
		}
		method, file = "editMessageMedia", "file"
		fields["message_id"], fields["media"] = strconv.FormatInt(message, 10), string(media)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := form.WriteField(k, v); err != nil {
			return err
		}
	}
	part, err := form.CreateFormFile(file, "chart.png")
	if err != nil {
		return err
	}
	_, err = part.Write(png)
	if err := errors.Join(err, form.Close()); err != nil {
		return err
	}
	return c.post(ctx, token, method, form.FormDataContentType(), &body, nil)
}

// Span writes a length of time in the language of the bot.
func Span(lang string, d time.Duration) string {
	days, hours, minutes := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	word := [3]string{"kun", "soat", "daqiqa"}
	if lang == "en" {
		word = [3]string{"d", "h", "min"}
	}
	switch {
	case days > 0:
		return fmt.Sprintf("%d %s %d %s", days, word[0], hours, word[1])
	case hours > 0:
		return fmt.Sprintf("%d %s %d %s", hours, word[1], minutes, word[2])
	}
	return fmt.Sprintf("%d %s", minutes, word[2])
}
