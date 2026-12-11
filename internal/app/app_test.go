package app

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"
)

func TestDefaultDBPath(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, tc := range []struct {
		goos string
		env  map[string]string
		want string
	}{
		{"darwin", nil, "/h/Library/Application Support/chesstrain/trainer.db"},
		{"linux", map[string]string{"XDG_DATA_HOME": "/x"}, "/x/chesstrain/trainer.db"},
		{"linux", nil, "/h/.local/share/chesstrain/trainer.db"},
	} {
		if got := DefaultDBPath(tc.goos, env(tc.env), "/h"); got != tc.want {
			t.Errorf("%s %v: %q, want %q", tc.goos, tc.env, got, tc.want)
		}
	}
}

func TestAlreadyRunning(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			io.WriteString(w, "chesstrain")
			return
		}
		http.NotFound(w, r)
	}))
	defer ok.Close()
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()

	c := &http.Client{Timeout: time.Second}
	host := func(s *httptest.Server) string { return s.Listener.Addr().String() }
	if !AlreadyRunning(host(ok), c) {
		t.Error("running trainer not recognised")
	}
	if AlreadyRunning(host(other), c) {
		t.Error("another server taken for a trainer")
	}
	if AlreadyRunning(closed, c) {
		t.Error("closed port taken for a trainer")
	}
}

func TestBrowserCommand(t *testing.T) {
	if c := BrowserCommand("darwin", "http://x"); c == nil || !slices.Equal(c.Args, []string{"open", "http://x"}) {
		t.Errorf("darwin: %v", c)
	}
	if c := BrowserCommand("linux", "http://x"); c == nil || !slices.Equal(c.Args, []string{"xdg-open", "http://x"}) {
		t.Errorf("linux: %v", c)
	}
	if c := BrowserCommand("windows", "http://x"); c != nil {
		t.Errorf("windows: %v", c)
	}
}

func TestRunFlagsOverride(t *testing.T) {
	dir := t.TempDir()
	white := filepath.Join(dir, "w.pgn")
	if err := os.WriteFile(white, []byte("[Event \"Only\"]\n\n1. d4 d5 2. Bf4 *\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, []string{"--white", white, "--no-browser", "--listen", "127.0.0.1:0", "--db",
			filepath.Join(dir, "db", "t.db")}, pw)
		pw.Close()
	}()
	var url string
	sc := bufio.NewScanner(pr)
	for sc.Scan() {
		if m := regexp.MustCompile(`http://\S+`).FindString(sc.Text()); m != "" {
			url = m
			break
		}
	}
	go io.Copy(io.Discard, pr)
	if url == "" {
		t.Fatalf("no URL printed; Run returned %v", <-done)
	}
	res, err := http.Get(url + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "chesstrain" {
		t.Fatalf("healthz: %q", b)
	}
	res, err = http.Get(url + "/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if !regexp.MustCompile(`Only`).Match(b) {
		t.Fatalf("home does not show the --white repertoire:\n%s", b)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}
