// Package web serves the trainer's pages. Pages and fragments are rendered with html/template; htmx swaps the
// #train fragment, and static/app.js applies the board state it carries to chessground.
package web

import (
	"embed"
	"encoding/json"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/store"
	"github.com/hperl/chesstrain/internal/train"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Health is the body of /healthz; the launcher uses it to recognise a running trainer.
const Health = "chesstrain"

var funcs = template.FuncMap{
	"json": func(v any) string {
		b, err := json.Marshal(v)
		if err != nil || string(b) == "null" {
			return "{}"
		}
		return string(b)
	},
	"shapes": func(s []rep.Shape) string {
		if len(s) == 0 {
			return "[]"
		}
		b, _ := json.Marshal(s)
		return string(b)
	},
	"join": func(s []string) string { return strings.Join(s, ",") },
	"turn": turn,
	"movable": func(m train.Mode) bool {
		return m == train.ModeLearn || m == train.ModeDrill || m == train.ModeWrong
	},
	// delay paces automatic moves: the user's own known moves go faster than the opponent's replies.
	"delay": func(v train.View) string {
		if turn(v.FEN) == v.Orientation {
			return "350ms"
		}
		return "500ms"
	},
	"title": func(s rep.Side) string {
		if s == "" {
			return ""
		}
		return strings.ToUpper(string(s[:1])) + string(s[1:])
	},
	"add": func(a, b int) int { return a + b },
}

// turn returns the colour to move in a FEN.
func turn(fen string) string {
	if f := strings.Fields(fen); len(f) > 1 && f[1] == "b" {
		return "black"
	}
	return "white"
}

type server struct {
	e     *train.Engine
	s     *store.Store
	pages map[string]*template.Template
}

// New returns the trainer's HTTP handler.
func New(e *train.Engine, s *store.Store) http.Handler {
	srv := &server{e: e, s: s, pages: map[string]*template.Template{}}
	for _, p := range []string{"home", "train", "legend"} {
		srv.pages[p] = template.Must(template.New("").Funcs(funcs).ParseFS(templateFS,
			"templates/layout.html", "templates/board.html", "templates/"+p+".html"))
	}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err) // the embedded folder always exists
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", srv.home)
	mux.HandleFunc("POST /settings", srv.settings)
	mux.HandleFunc("POST /train/{side}", srv.start)
	mux.HandleFunc("GET /train", srv.trainPage)
	mux.HandleFunc("POST /train/advance", srv.advance)
	mux.HandleFunc("POST /train/move", srv.move)
	mux.HandleFunc("POST /train/next", srv.next)
	mux.HandleFunc("POST /train/more", srv.more)
	mux.HandleFunc("GET /train/review", srv.review)
	mux.HandleFunc("GET /legend", func(w http.ResponseWriter, r *http.Request) { srv.page(w, "legend", nil) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(Health)) })
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	// Other web pages open in the same browser must not be able to post moves or settings.
	return http.NewCrossOriginProtection().Handler(mux)
}

func (srv *server) page(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := srv.pages[name].ExecuteTemplate(w, "layout", data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

func (srv *server) fragment(w http.ResponseWriter, v train.View, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := srv.pages["train"].ExecuteTemplate(w, "board", v); err != nil {
		log.Printf("render board: %v", err)
	}
}

func fail(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	http.Error(w, "Something went wrong: "+err.Error(), http.StatusInternalServerError)
}

type homeData struct {
	train.HomeView
	NewPerDay int
	Resume    bool
}

func (srv *server) home(w http.ResponseWriter, r *http.Request) {
	perDay, err := srv.s.NewPerDay()
	if err != nil {
		fail(w, err)
		return
	}
	h, err := srv.e.Home()
	if err != nil {
		fail(w, err)
		return
	}
	cur, err := srv.e.Current()
	if err != nil {
		fail(w, err)
		return
	}
	srv.page(w, "home", homeData{
		HomeView:  h,
		NewPerDay: perDay,
		Resume:    cur.Mode != train.ModeDone,
	})
}

func (srv *server) settings(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.FormValue("new_per_day"))
	if err == nil {
		err = srv.s.SetNewPerDay(n)
	}
	if err != nil {
		http.Error(w, "New positions per day must be a number from 1 to 100.", http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (srv *server) start(w http.ResponseWriter, r *http.Request) {
	side := rep.Side(r.PathValue("side"))
	rp := srv.e.Reps[side]
	if rp == nil {
		http.Error(w, "Unknown side.", http.StatusBadRequest)
		return
	}
	chapter := -1
	if c := r.FormValue("chapter"); c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || n < 0 || n >= len(rp.Chapters) {
			http.Error(w, "Unknown chapter.", http.StatusBadRequest)
			return
		}
		chapter = n
	}
	start := func() (train.View, error) { return srv.e.Start(side, chapter) }
	if r.FormValue("more") != "" {
		start = func() (train.View, error) { return srv.e.StartMore(side) }
	}
	if _, err := start(); err != nil {
		fail(w, err)
		return
	}
	http.Redirect(w, r, "/train", http.StatusSeeOther)
}

func (srv *server) trainPage(w http.ResponseWriter, r *http.Request) {
	v, err := srv.e.Current()
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	srv.page(w, "train", v)
}

// formInt reads a non-negative number from the request.
func formInt(w http.ResponseWriter, r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(r.FormValue(name))
	if err != nil || n < 0 {
		http.Error(w, "Bad "+name+".", http.StatusBadRequest)
		return 0, false
	}
	return n, true
}

func (srv *server) advance(w http.ResponseWriter, r *http.Request) {
	if seq, ok := formInt(w, r, "seq"); ok {
		v, err := srv.e.Advance(seq)
		srv.fragment(w, v, err)
	}
}

func (srv *server) move(w http.ResponseWriter, r *http.Request) {
	seq, ok := formInt(w, r, "seq")
	if !ok {
		return
	}
	uci := r.FormValue("uci")
	if len(uci) < 4 || len(uci) > 5 {
		http.Error(w, "Bad move.", http.StatusBadRequest)
		return
	}
	v, err := srv.e.Move(seq, uci)
	srv.fragment(w, v, err)
}

func (srv *server) next(w http.ResponseWriter, r *http.Request) {
	if seq, ok := formInt(w, r, "seq"); ok {
		v, err := srv.e.NextLine(seq)
		srv.fragment(w, v, err)
	}
}

func (srv *server) more(w http.ResponseWriter, r *http.Request) {
	if seq, ok := formInt(w, r, "seq"); ok {
		v, err := srv.e.LearnMore(seq)
		srv.fragment(w, v, err)
	}
}

func (srv *server) review(w http.ResponseWriter, r *http.Request) {
	if p, ok := formInt(w, r, "ply"); ok {
		v, err := srv.e.Review(p)
		srv.fragment(w, v, err)
	}
}
