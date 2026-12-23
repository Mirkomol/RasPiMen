// Package run executes host commands with a predictable locale, a timeout and
// errors that carry the command's stderr.
package run

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ErrNotInstalled reports that the required host tool is missing.
var ErrNotInstalled = errors.New("required tool is not installed")

// Command prepares a command with LC_ALL=C so output stays parseable.
// Arguments are never passed through a shell.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

// Output runs a command and returns its stdout.
func Output(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := Command(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("%s: %w", name, ErrNotInstalled)
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s: %w %s", name, ctx.Err(), strings.TrimSpace(stdout.String()+stderr.String()))
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s: %s", name, msg)
	}
	return stdout.String(), nil
}

// Lines runs a long-lived command and passes each output line to emit until the
// command exits, ctx ends or emit fails.
func Lines(ctx context.Context, emit func(string) error, name string, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := Command(ctx, name, args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = ScanLines(pipe, emit)
	cancel()
	_ = cmd.Wait()
	return err
}

// ScanLines emits lines, cutting very long ones instead of failing on them.
func ScanLines(r io.Reader, emit func(string) error) error {
	br := bufio.NewReaderSize(r, 32*1024)
	for {
		raw, isPrefix, err := br.ReadLine()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
				return nil
			}
			return err
		}
		line := strings.ToValidUTF8(string(raw), "\uFFFD")
		for isPrefix && err == nil {
			_, isPrefix, err = br.ReadLine()
		}
		if err := emit(line); err != nil {
			return err
		}
	}
}
