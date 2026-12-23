package docker

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Mirkomol/RasPiMen/internal/run"
)

func frame(s string) []byte {
	h := make([]byte, 8)
	h[0] = 1
	binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
	return append(h, s...)
}

func TestDemux(t *testing.T) {
	raw := append(append(frame("hello "), frame("")...), frame("world\nnext\n")...)
	var got []string
	err := run.ScanLines(&demux{r: bytes.NewReader(raw)}, func(s string) error { got = append(got, s); return nil })
	if err != nil || fmt.Sprint(got) != "[hello world next]" {
		t.Errorf("got %q err %v", got, err)
	}
}

// fakeDocker serves a private socket, so tests never reach a real Docker.
func fakeDocker(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "rpm") // t.TempDir can exceed the socket path limit
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close(); os.Remove(dir) })
	return New(sock)
}

func TestContainersDeduplicatesPorts(t *testing.T) {
	c := fakeDocker(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"Id":"abc","Names":["/web"],"State":"running","Labels":{"com.docker.compose.project":"p"},
			"Ports":[{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8081,"Type":"tcp"},{"IP":"::","PrivatePort":80,"PublicPort":8081,"Type":"tcp"},{"PrivatePort":443,"Type":"tcp"}]}]`)
	})
	got, err := c.Containers(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "web" || got[0].Project != "p" || len(got[0].Ports) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestErrors(t *testing.T) {
	if _, err := New("/nonexistent.sock").Containers(t.Context(), false); !errors.Is(err, ErrUnavailable) {
		t.Errorf("missing socket: %v", err)
	}
	c := fakeDocker(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(409)
		fmt.Fprint(w, `{"message":"image is in use"}`)
	})
	if err := c.RemoveImage(t.Context(), "abcdefabcdef"); err == nil || err.Error() != "docker: image is in use" {
		t.Errorf("got %v", err)
	}
	if err := c.Do(t.Context(), "../images", "start"); !errors.Is(err, ErrBadID) {
		t.Errorf("bad id: %v", err)
	}
}
