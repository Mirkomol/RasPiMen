package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestFollowSeesAllOutput(t *testing.T) {
	var m Manager
	step := make(chan struct{})
	j, err := m.Start("x", "t", func(_ context.Context, out io.Writer) error {
		fmt.Fprint(out, "one ")
		<-step
		fmt.Fprint(out, "two")
		return errors.New("boom")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start("x", "t", nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("second job of same kind: %v", err)
	}
	close(step)
	var got strings.Builder
	if err := j.Follow(t.Context(), func(s string) error { got.WriteString(s); return nil }); err != nil {
		t.Fatal(err)
	}
	if got.String() != "one two" {
		t.Errorf("output = %q", got.String())
	}
	if v := j.View(); v.Status != Failed || v.Error != "boom" {
		t.Errorf("view = %+v", v)
	}
}

func TestOutputIsBounded(t *testing.T) {
	var m Manager
	j, _ := m.Start("x", "t", func(_ context.Context, out io.Writer) error {
		for range 20 {
			fmt.Fprint(out, strings.Repeat("a", maxOutput/10))
		}
		return nil
	})
	m.Wait()
	n := 0
	_ = j.Follow(t.Context(), func(s string) error { n += len(s); return nil })
	if n != maxOutput {
		t.Errorf("kept %d bytes", n)
	}
}
