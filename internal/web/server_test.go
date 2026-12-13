package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
	"github.com/hperl/chesstrain/internal/store"
	"github.com/hperl/chesstrain/internal/train"
)

type env struct {
	t   *testing.T
	srv *httptest.Server
	c   *http.Client
	r   *rep.Repertoire
	s   *store.Store
	now time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	data, err := os.ReadFile("../rep/testdata/mini.pgn")
	if err != nil {
		t.Fatal(err)
	}
	r, err := rep.Load("white", data)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	v := &env{t: t, r: r, s: s, now: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	e := &train.Engine{Reps: map[rep.Side]*rep.Repertoire{"white": r}, Store: s, Now: func() time.Time { return v.now }}
	v.srv = httptest.NewServer(New(e, s))
	t.Cleanup(v.srv.Close)
	jar, _ := cookiejar.New(nil)
	v.c = &http.Client{Jar: jar}
	return v
}

func (v *env) do(method, path string, form url.Values) (int, string) {
	v.t.Helper()
	req, err := http.NewRequestWithContext(v.t.Context(), method, v.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		v.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := v.c.Do(req)
	if err != nil {
		v.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func attr(t *testing.T, html, name string) string {
	t.Helper()
	m := regexp.MustCompile(`id="train"[^>]*\s` + name + `="([^"]*)"`).FindStringSubmatch(html)
	if m == nil {
		t.Fatalf("no %s on #train in:\n%s", name, html)
	}
	return m[1]
}

func TestHealthz(t *testing.T) {
	v := newEnv(t)
	if code, body := v.do("GET", "/healthz", nil); code != 200 || body != "chesstrain" {
		t.Fatalf("healthz: %d %q", code, body)
	}
}

func TestHomeShowsCounts(t *testing.T) {
	v := newEnv(t)
	code, body := v.do("GET", "/", nil)
	if code != 200 {
		t.Fatalf("home: %d", code)
	}
	for _, want := range []string{"Mini A", "Mini B", `data-due="0"`, `data-new="6"`} {
		if !strings.Contains(body, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	if n := strings.Count(body, "<progress"); n != 2 {
		t.Errorf("%d progress bars, want 2", n)
	}
}

func TestStartAndMove(t *testing.T) {
	v := newEnv(t)
	if code, _ := v.do("POST", "/train/white", url.Values{}); code != 200 {
		t.Fatalf("start: %d", code)
	}
	_, page := v.do("GET", "/train", nil)
	if attr(t, page, "data-mode") != "learn" || attr(t, page, "data-ply") != "0" {
		t.Fatalf("start page:\n%s", page)
	}
	_, frag := v.do("POST", "/train/move", url.Values{"seq": {attr(t, page, "data-seq")}, "uci": {"d2d4"}})
	if attr(t, frag, "data-mode") != "auto" || !strings.Contains(frag, `hx-post="/train/advance"`) ||
		!strings.Contains(frag, "load delay:500ms") || strings.Contains(frag, "<html") {
		t.Fatalf("after move:\n%s", frag)
	}
	_, frag = v.do("POST", "/train/advance", url.Values{"seq": {attr(t, frag, "data-seq")}})
	if attr(t, frag, "data-ply") != "2" || attr(t, frag, "data-mode") != "learn" {
		t.Fatalf("after advance:\n%s", frag)
	}
}

func TestDrillFragmentHasNoComments(t *testing.T) {
	v := newEnv(t)
	for k := range v.r.CardLines {
		c := srs.Card{Due: v.now.Add(-time.Hour), Stability: 5, Difficulty: 5, ScheduledDays: 5, Reps: 3,
			State: fsrs.Review, LastReview: v.now.Add(-120 * time.Hour)}
		if err := v.s.SaveReview(k, c, fsrs.ReviewLog{Rating: fsrs.Good, Review: c.LastReview}, false); err != nil {
			t.Fatal(err)
		}
	}
	v.do("POST", "/train/white", url.Values{})
	_, page := v.do("GET", "/train", nil)
	if attr(t, page, "data-mode") != "drill" || attr(t, page, "data-shapes") != "[]" {
		t.Fatalf("drill page:\n%s", page)
	}
	for _, c := range []string{"Own comment", "Bishop out", "Opp comment", "Solid", "Pawn to e3", "Transposes"} {
		if strings.Contains(page, c) {
			t.Errorf("drill page shows %q", c)
		}
	}
}

func TestReloadKeepsPosition(t *testing.T) {
	v := newEnv(t)
	_, page := v.do("POST", "/train/white", url.Values{})
	v.do("POST", "/train/move", url.Values{"seq": {attr(t, page, "data-seq")}, "uci": {"d2d4"}})
	_, a := v.do("GET", "/train", nil)
	_, b := v.do("GET", "/train", nil)
	if attr(t, a, "data-fen") != attr(t, b, "data-fen") || attr(t, a, "data-ply") != "1" || attr(t, b, "data-ply") != "1" {
		t.Fatalf("reload moved:\n%s\n%s", a, b)
	}
}

func TestStaticEmbedded(t *testing.T) {
	v := newEnv(t)
	for _, p := range []string{"/static/vendor/htmx.min.js", "/static/vendor/chessground.min.js", "/static/app.js", "/static/app.css"} {
		if code, _ := v.do("GET", p, nil); code != 200 {
			t.Errorf("%s: %d", p, code)
		}
	}
}

func TestBadInput(t *testing.T) {
	v := newEnv(t)
	for _, tc := range []struct {
		method, path string
		form         url.Values
		want         int
	}{
		{"POST", "/train/green", url.Values{}, 400},
		{"POST", "/train/white", url.Values{"chapter": {"9"}}, 400},
		{"POST", "/train/move", url.Values{"seq": {"x"}, "uci": {"d2d4"}}, 400},
		{"POST", "/train/next", url.Values{}, 400},
		{"POST", "/settings", url.Values{"new_per_day": {"0"}}, 400},
	} {
		if code, _ := v.do(tc.method, tc.path, tc.form); code != tc.want {
			t.Errorf("%s %s %v: %d, want %d", tc.method, tc.path, tc.form, code, tc.want)
		}
	}
	if code, _ := v.do("POST", "/settings", url.Values{"new_per_day": {"20"}}); code != 200 {
		t.Errorf("settings: %d", code)
	}
	if n, _ := v.s.NewPerDay(); n != 20 {
		t.Errorf("new per day = %d, want 20", n)
	}
}

func TestCrossSiteRequestsRejected(t *testing.T) {
	v := newEnv(t)
	_, page := v.do("POST", "/train/white", url.Values{})
	for _, h := range []map[string]string{
		{"Sec-Fetch-Site": "cross-site"},
		{"Origin": "https://evil.example"},
	} {
		req, err := http.NewRequestWithContext(t.Context(), "POST", v.srv.URL+"/train/move",
			strings.NewReader(url.Values{"seq": {attr(t, page, "data-seq")}, "uci": {"d2d4"}}.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for k, val := range h {
			req.Header.Set(k, val)
		}
		res, err := v.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%v: status %d, want 403", h, res.StatusCode)
		}
	}
	req, _ := http.NewRequestWithContext(t.Context(), "POST", v.srv.URL+"/train/next", strings.NewReader("seq=0"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := v.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("same-origin request: %d, want 200", res.StatusCode)
	}
}

// limitUsed stores every card but two new ones as learned, with one of them introduced today, so a daily limit of 1
// is used up while new moves remain.
func (v *env) limitUsed() {
	v.t.Helper()
	if err := v.s.SetNewPerDay(1); err != nil {
		v.t.Fatal(err)
	}
	newOnes := map[rep.CardKey]bool{v.r.Lines[1].Nodes[4].Card("white"): true, v.r.Lines[2].Nodes[2].Card("white"): true}
	today := v.r.Lines[0].Nodes[6].Card("white")
	for k := range v.r.CardLines {
		if newOnes[k] {
			continue
		}
		c := srs.Card{Due: v.now.Add(72 * time.Hour), Stability: 5, Difficulty: 5, ScheduledDays: 5, Reps: 3,
			State: fsrs.Review, LastReview: v.now.Add(-48 * time.Hour)}
		log := fsrs.ReviewLog{Rating: fsrs.Good, Review: c.LastReview}
		if k == today {
			log.Review = v.now // introduced_at is the review time
		}
		if err := v.s.SaveReview(k, c, log, k == today); err != nil {
			v.t.Fatal(err)
		}
	}
}

func TestLearnMoreFromDoneScreen(t *testing.T) {
	v := newEnv(t)
	v.limitUsed()
	v.do("POST", "/train/white", url.Values{})
	_, page := v.do("GET", "/train", nil)
	if attr(t, page, "data-mode") != "done" || !strings.Contains(page, `hx-post="/train/more"`) ||
		!strings.Contains(page, "Learn 1 more") {
		t.Fatalf("done page without Learn more:\n%s", page)
	}
	code, frag := v.do("POST", "/train/more", url.Values{"seq": {attr(t, page, "data-seq")}})
	if code != 200 || attr(t, frag, "data-mode") == "done" {
		t.Fatalf("Learn more: %d\n%s", code, frag)
	}
	if code, _ := v.do("POST", "/train/more", url.Values{"seq": {"x"}}); code != 400 {
		t.Errorf("bad seq: %d, want 400", code)
	}
}

func TestLearnMoreFromHome(t *testing.T) {
	v := newEnv(t)
	v.limitUsed()
	_, home := v.do("GET", "/", nil)
	if !strings.Contains(home, `name="more"`) || !strings.Contains(home, "Learn 1 more") {
		t.Fatalf("home without Learn more:\n%s", home)
	}
	v.do("POST", "/train/white", url.Values{"more": {"1"}})
	if _, page := v.do("GET", "/train", nil); attr(t, page, "data-mode") == "done" {
		t.Fatalf("Learn more from home did not start training:\n%s", page)
	}
}
