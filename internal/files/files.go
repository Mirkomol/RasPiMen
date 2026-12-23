// Package files is the file manager. A signed-in user has root-level access by
// design, so the checks here prevent accidents rather than restrict paths.
package files

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"
)

const MaxEdit = 2 << 20

var (
	ErrBadPath   = errors.New("the path must be absolute")
	ErrBadName   = errors.New("invalid file name")
	ErrProtected = errors.New("system folders cannot be deleted or moved")
	ErrExists    = errors.New("a file with this name already exists")
	ErrTooLarge  = errors.New("the file is too large to edit in the browser")
	ErrBinary    = errors.New("this is not a text file")
	ErrChanged   = errors.New("the file was changed by someone else")
	ErrNotFile   = errors.New("this is not a regular file")
)

type Entry struct {
	Name     string `json:"name"`
	Dir      bool   `json:"dir"`
	Link     string `json:"link,omitempty"`
	Size     int64  `json:"size"`
	Mode     string `json:"mode"`
	Modified int64  `json:"modified"`
}

func Clean(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", ErrBadPath
	}
	return filepath.Clean(path), nil
}

func validName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 255 && !strings.ContainsAny(name, "/\x00")
}

func List(path string) ([]Entry, error) {
	path, err := Clean(path)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, it := range items {
		info, err := it.Info()
		if err != nil {
			continue
		}
		e := Entry{Name: it.Name(), Dir: it.IsDir(), Size: info.Size(), Mode: info.Mode().String(), Modified: info.ModTime().UnixMilli()}
		if info.Mode()&fs.ModeSymlink != 0 {
			full := filepath.Join(path, it.Name())
			e.Link, _ = os.Readlink(full)
			if target, err := os.Stat(full); err == nil {
				e.Dir, e.Size = target.IsDir(), target.Size()
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

type Text struct {
	Content  string `json:"content"`
	Modified int64  `json:"modified"`
}

func ReadText(path string) (Text, error) {
	f, info, err := OpenRegular(path)
	if err != nil {
		return Text{}, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxEdit+1))
	if err != nil {
		return Text{}, err
	}
	if len(raw) > MaxEdit {
		return Text{}, ErrTooLarge
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return Text{}, ErrBinary
	}
	return Text{string(raw), info.ModTime().UnixMilli()}, nil
}

// OpenRegular refuses pipes and devices, which could block forever.
func OpenRegular(path string) (*os.File, fs.FileInfo, error) {
	path, err := Clean(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, ErrNotFile
	}
	f, err := os.Open(path)
	return f, info, err
}

// WriteText saves an edited file. modified is the time the editor loaded it, so
// a change made meanwhile is not overwritten silently; 0 creates a new file.
func WriteText(path, content string, modified int64) (int64, error) {
	path, err := Clean(path)
	if err != nil {
		return 0, err
	}
	if len(content) > MaxEdit {
		return 0, ErrTooLarge
	}
	if modified == 0 {
		if !validName(filepath.Base(path)) {
			return 0, ErrBadName
		}
	} else {
		// Replace the target of a symlink, not the link itself.
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return 0, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return 0, err
		}
		if info.ModTime().UnixMilli() != modified {
			return 0, ErrChanged
		}
	}
	if err := replace(path, strings.NewReader(content), modified != 0); err != nil {
		return 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.ModTime().UnixMilli(), nil
}

// Upload streams a file into dir. An interrupted upload leaves no partial file.
func Upload(dir, name string, body io.Reader, overwrite bool) error {
	dir, err := Clean(dir)
	if err != nil {
		return err
	}
	if !validName(name) {
		return ErrBadName
	}
	return replace(filepath.Join(dir, name), body, overwrite)
}

func replace(path string, body io.Reader, overwrite bool) error {
	dir := filepath.Dir(path)
	if info, err := os.Lstat(path); err == nil && (!overwrite || info.IsDir()) {
		return ErrExists
	}
	tmp, err := os.CreateTemp(dir, ".raspimen-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := io.Copy(tmp, body); err != nil {
		return err
	}
	mode, owner := fs.FileMode(0o644), dir
	if info, err := os.Stat(path); err == nil {
		mode, owner = info.Mode().Perm(), path
	}
	// FAT drives support neither modes nor owners, so failures are not fatal.
	_ = tmp.Chmod(mode)
	inherit(tmp.Name(), owner)
	if err := tmp.Sync(); err != nil {
		return err
	}
	if !overwrite { // someone may have created the name during a long upload
		if _, err := os.Lstat(path); err == nil {
			return ErrExists
		}
	}
	return os.Rename(tmp.Name(), path)
}

// inherit gives new files the owner of their folder. Otherwise everything
// uploaded by the root service would be unusable for the normal user.
func inherit(path, from string) {
	if info, err := os.Stat(from); err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			_ = os.Lchown(path, int(st.Uid), int(st.Gid))
		}
	}
}

func Mkdir(path string) error {
	path, err := Clean(path)
	if err != nil {
		return err
	}
	if !validName(filepath.Base(path)) {
		return ErrBadName
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return err
	}
	inherit(path, filepath.Dir(path))
	return nil
}

// systemTrees hold the operating system. Nothing inside them can be deleted or
// moved from the panel; use the terminal for that.
var systemTrees = []string{"/bin", "/boot", "/dev", "/lib", "/lib64", "/proc", "/run", "/sbin", "/sys", "/usr"}

// protected reports whether a cleaned path must not be deleted or moved.
func protected(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) <= 1 { // "/" and its direct children
		return true
	}
	if len(parts) == 2 && (parts[0] == "home" || parts[0] == "var" || parts[0] == "etc" && parts[1] == "ssh") {
		return true
	}
	for _, tree := range systemTrees {
		if strings.HasPrefix(path, tree+"/") {
			return true
		}
	}
	return false
}

// resolve follows symlinks in the parent folder, so a link cannot lead a
// deletion into a protected tree. The last element itself is not followed.
func resolve(path string) (string, error) {
	path, err := Clean(path)
	if err != nil {
		return "", err
	}
	if protected(path) {
		return "", ErrProtected
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	if path = filepath.Join(dir, filepath.Base(path)); protected(path) {
		return "", ErrProtected
	}
	return path, nil
}

func Rename(from, to string) error {
	from, err := resolve(from)
	if err != nil {
		return err
	}
	if to, err = Clean(to); err != nil {
		return err
	}
	if !validName(filepath.Base(to)) {
		return ErrBadName
	}
	if _, err := os.Lstat(to); err == nil {
		return ErrExists
	}
	return os.Rename(from, to)
}

func Delete(path string) error {
	path, err := resolve(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// Archive streams a folder as tar.gz.
func Archive(w io.Writer, dir string) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	base := filepath.Dir(dir)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped
		}
		return archiveOne(tw, base, p, d)
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func archiveOne(tw *tar.Writer, base, p string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return nil
	}
	link := ""
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		link, _ = os.Readlink(p)
	case !info.IsDir() && !info.Mode().IsRegular():
		return nil // sockets, pipes and devices
	}
	h, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	if h.Name, err = filepath.Rel(base, p); err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return tw.WriteHeader(h)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	n, err := io.Copy(tw, io.LimitReader(f, h.Size))
	if err == nil && n < h.Size { // the file shrank while being read
		_, err = io.CopyN(tw, zeros{}, h.Size-n)
	}
	return err
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }
