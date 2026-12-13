// Package app is the chesstrain command: flags and defaults, opening the browser, and running the server.
package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hperl/chesstrain/internal/freq"
	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/store"
	"github.com/hperl/chesstrain/internal/train"
	"github.com/hperl/chesstrain/internal/web"
	"github.com/hperl/chesstrain/repertoire"
)

// DefaultListen is where the trainer serves unless --listen says otherwise.
const DefaultListen = "127.0.0.1:8090"

// DefaultDBPath is the database location in the OS's usual place for app data.
func DefaultDBPath(goos string, getenv func(string) string, home string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "chesstrain", "trainer.db")
	}
	if x := getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "chesstrain", "trainer.db")
	}
	return filepath.Join(home, ".local", "share", "chesstrain", "trainer.db")
}

// AlreadyRunning reports whether a chesstrain server answers at addr.
func AlreadyRunning(addr string, client *http.Client) bool {
	res, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64))
	return err == nil && res.StatusCode == http.StatusOK && string(b) == web.Health
}

// BrowserCommand returns the command that opens url in the default browser, or nil if the OS isn't supported.
func BrowserCommand(goos, url string) *exec.Cmd {
	switch goos {
	case "darwin":
		return exec.Command("open", url)
	case "linux", "freebsd", "openbsd", "netbsd":
		return exec.Command("xdg-open", url)
	}
	return nil
}

func openBrowser(url string, stdout io.Writer) {
	cmd := BrowserCommand(runtime.GOOS, url)
	if cmd == nil {
		return
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stdout, "could not open the browser: %v\n", err)
		return
	}
	go cmd.Wait()
}

// browserURL turns a listen address into a URL a browser on this machine can open.
func browserURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// Run is the whole command. It returns when ctx is cancelled (after a graceful shutdown) or on error.
func Run(ctx context.Context, args []string, stdout io.Writer) error {
	home, _ := os.UserHomeDir()
	fs := flag.NewFlagSet("chesstrain", flag.ContinueOnError)
	fs.SetOutput(stdout)
	listen := fs.String("listen", DefaultListen, "address to serve on")
	dbPath := fs.String("db", DefaultDBPath(runtime.GOOS, os.Getenv, home), "progress database")
	whiteFile := fs.String("white", "", "White repertoire PGN (default: the embedded one)")
	blackFile := fs.String("black", "", "Black repertoire PGN (default: the embedded one)")
	noBrowser := fs.Bool("no-browser", false, "don't open the browser")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if !strings.HasSuffix(*listen, ":0") && AlreadyRunning(*listen, &http.Client{Timeout: time.Second}) {
		url := browserURL(*listen)
		fmt.Fprintf(stdout, "chesstrain is already running at %s\n", url)
		if !*noBrowser {
			openBrowser(url, stdout)
		}
		return nil
	}

	reps := map[rep.Side]*rep.Repertoire{}
	for _, src := range []struct {
		side rep.Side
		file string
		data []byte
		freq []byte
	}{
		{"white", *whiteFile, repertoire.White(), repertoire.WhiteFrequency()},
		{"black", *blackFile, repertoire.Black(), repertoire.BlackFrequency()},
	} {
		data := src.data
		if src.file != "" {
			b, err := os.ReadFile(src.file)
			if err != nil {
				return err
			}
			data = b
		}
		r, err := loadRepertoire(src.side, data, src.freq)
		if err != nil {
			return fmt.Errorf("%s repertoire: %w", src.side, err)
		}
		reps[src.side] = r
	}

	s, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", *dbPath, err)
	}
	defer s.Close()

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	e := &train.Engine{Reps: reps, Store: s, Now: time.Now}
	srv := &http.Server{Handler: web.New(e, s), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	url := browserURL(ln.Addr().String())
	fmt.Fprintf(stdout, "chesstrain is serving at %s (progress in %s)\n", url, *dbPath)
	if !*noBrowser {
		openBrowser(url, stdout)
	}

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// loadRepertoire builds a repertoire and, when there is frequency data, sets how likely each position is, so new
// lines come most likely first. Positions are matched by key, so the data also fits a study passed with --white or
// --black as far as it shares positions with the embedded one.
func loadRepertoire(side rep.Side, pgnData, freqData []byte) (*rep.Repertoire, error) {
	r, err := rep.Load(side, pgnData)
	if err != nil {
		return nil, err
	}
	t, err := freq.Load(freqData)
	if err != nil {
		return nil, fmt.Errorf("frequencies: %w", err)
	}
	if len(t.Positions) > 0 {
		r.SetReach(t.Prob)
	}
	return r, nil
}
