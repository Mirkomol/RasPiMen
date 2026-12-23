package files

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUploadOverwriteRules(t *testing.T) {
	dir := t.TempDir()
	if err := Upload(dir, "a.txt", strings.NewReader("one"), false); err != nil {
		t.Fatal(err)
	}
	if err := Upload(dir, "a.txt", strings.NewReader("two"), false); !errors.Is(err, ErrExists) {
		t.Fatalf("overwrote without permission: %v", err)
	}
	if err := Upload(dir, "a.txt", strings.NewReader("two"), true); err != nil {
		t.Fatal(err)
	}
	if err := Upload(dir, "../evil", strings.NewReader("x"), true); !errors.Is(err, ErrBadName) {
		t.Fatalf("bad name accepted: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	items, _ := os.ReadDir(dir)
	if string(raw) != "two" || len(items) != 1 {
		t.Errorf("content %q, %d files left", raw, len(items))
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("connection lost") }

func TestInterruptedUploadLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	if err := Upload(dir, "a", io.MultiReader(strings.NewReader("part"), brokenReader{}), false); err == nil {
		t.Fatal("no error")
	}
	if items, _ := os.ReadDir(dir); len(items) != 0 {
		t.Errorf("%d files left behind", len(items))
	}
}

func TestEditKeepsModeAndDetectsConflict(t *testing.T) {
	p := filepath.Join(t.TempDir(), "run.sh")
	if err := os.WriteFile(p, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	txt, err := ReadText(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteText(p, "new", txt.Modified); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(p)
	if info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v", info.Mode())
	}
	later := time.Now().Add(time.Hour)
	_ = os.Chtimes(p, later, later)
	if _, err := WriteText(p, "newer", txt.Modified); !errors.Is(err, ErrChanged) {
		t.Errorf("conflict not detected: %v", err)
	}
}

// Only the pure predicate is tested with real system paths. Never call Delete
// or Rename with them: a bug would destroy the developer's machine.
func TestProtected(t *testing.T) {
	for _, p := range []string{"/", "/etc", "/opt", "/home/user", "/boot/firmware/config.txt", "/usr/bin/ls", "/etc/ssh", "/var/lib"} {
		if !protected(p) {
			t.Errorf("%q is not protected", p)
		}
	}
	for _, p := range []string{"/home/user/notes", "/opt/app", "/mnt/usb/x", "/usrlocal/x", "/var/www/html"} {
		if protected(p) {
			t.Errorf("%q is protected", p)
		}
	}
}

func TestDeleteRemovesLinkNotTarget(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "keep"), filepath.Join(dir, "link")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Delete(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Error("the link target was deleted")
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("the link still exists")
	}
}

func TestReadTextRejectsBinary(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b")
	_ = os.WriteFile(p, []byte{0, 1, 2}, 0o644)
	if _, err := ReadText(p); !errors.Is(err, ErrBinary) {
		t.Errorf("got %v", err)
	}
}

func TestArchive(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	_ = os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "sub", "f"), []byte("hi"), 0o644)
	var buf bytes.Buffer
	if err := Archive(&buf, dir); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		names = append(names, strings.TrimSuffix(h.Name, "/"))
	}
	if strings.Join(names, " ") != "data data/sub data/sub/f" {
		t.Errorf("names = %v", names)
	}
}
