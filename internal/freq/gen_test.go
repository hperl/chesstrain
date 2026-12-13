package freq

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/hperl/chesstrain/internal/rep"
)

const (
	afterD4    = "rnbqkbnr/pppppppp/8/8/3P4/8/PPP1PPPP/RNBQKBNR b KQkq -"
	afterD5Bf4 = "rnbqkbnr/ppp1pppp/8/3p4/3P1B2/8/PPP1PPPP/RN1QKBNR b KQkq -"
)

const games = `[Event "a"]
[White "me"]
[Black "x"]
[TimeControl "300+3"]
[Result "1-0"]

1. d4 { [%clk 0:05:00] } d5 2. Bf4 Nf6 3. e3 1-0

[Event "b"]
[White "Me"]
[Black "y"]
[Result "0-1"]

1. d4 e5 2. dxe5 0-1

[Event "c"]
[White "z"]
[Black "me"]
[Result "*"]

1. d4 d5 *

[Event "daily"]
[White "me"]
[Black "w"]
[TimeControl "1/86400"]
[Result "*"]

1. d4 d5 2. Bf4 c5 *

[Event "correspondence"]
[White "me"]
[Black "u"]
[TimeControl "2 days per move"]
[Result "*"]

1. d4 d5 2. Bf4 c5 *

[Event "variant"]
[White "me"]
[Black "v"]
[Variant "Chess960"]
[Result "*"]

1. d4 d5 2. Bf4 c5 *
`

func TestCountOwn(t *testing.T) {
	wanted := map[string]bool{afterD4: true, afterD5Bf4: true}
	got := map[string]*Counts{}
	n, err := CountOwn([]byte(games), "white", wanted, got)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("counted %d games, want 2 (the user's standard non-daily White games)", n)
	}
	want := map[string]*Counts{
		afterD4:    {Total: 2, Moves: map[string]int{"d7d5": 1, "e7e5": 1}},
		afterD5Bf4: {Total: 1, Moves: map[string]int{"g8f6": 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("counts = %v, want %v", dump(got), dump(want))
	}
}

func dump(m map[string]*Counts) string {
	s := ""
	for k, c := range m {
		s += fmt.Sprintf("%q: %+v; ", k, *c)
	}
	return s
}

func TestWanted(t *testing.T) {
	r, err := rep.Load("white", []byte("[Event \"a\"]\n[Result \"*\"]\n\n1. d4 d5 2. Bf4 Nf6 *\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := Wanted(r); !reflect.DeepEqual(got, map[string]bool{afterD4: true, afterD5Bf4: true}) {
		t.Fatalf("Wanted = %v", got)
	}
}

func TestExplorerFetch(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		q := r.URL.Query()
		if r.Header.Get("Authorization") != "Bearer tok" || q.Get("fen") != afterD4+" 0 1" ||
			q.Get("ratings") != "1400,1600" || q.Get("speeds") != "blitz,rapid" || q.Get("variant") != "standard" {
			http.Error(w, "bad request: "+r.URL.RawQuery, http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"white":50,"draws":10,"black":40,"moves":[{"uci":"d7d5","white":30,"draws":5,"black":25},{"uci":"g8f6","white":20,"draws":5,"black":15}]}`)
	}))
	defer srv.Close()

	e := &Explorer{BaseURL: srv.URL, Token: "tok", Source: Source{Ratings: "1400,1600", Speeds: "blitz,rapid"}, Wait: time.Millisecond}
	c, err := e.Fetch(t.Context(), afterD4)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Counts{Total: 100, Moves: map[string]int{"d7d5": 60, "g8f6": 40}}); !reflect.DeepEqual(c, want) {
		t.Fatalf("Fetch = %+v, want %+v (after one 429 retry)", c, want)
	}
}

func TestSync(t *testing.T) {
	src := Source{Ratings: "1400,1600", Speeds: "blitz,rapid"}
	db := &Counts{Total: 5, Moves: map[string]int{"d7d5": 5}}
	own := &Counts{Total: 1, Moves: map[string]int{"d7d5": 1}}
	tb := Table{Source: src, Positions: map[string]Position{
		"kept": {DB: db, Own: own},
		"gone": {DB: db},
	}}
	tb.Sync(map[string]bool{"kept": true, "new": true}, src, nil)
	if _, ok := tb.Positions["gone"]; ok {
		t.Error("position no longer in the repertoire was kept")
	}
	if p := tb.Positions["kept"]; p.DB != db || p.Own != own {
		t.Errorf("kept position lost data: %+v", p)
	}
	if got := tb.Missing(); !reflect.DeepEqual(got, []string{"new"}) {
		t.Errorf("Missing = %v, want [new]", got)
	}

	// New own counts replace the old ones everywhere; positions without games lose theirs.
	tb.Sync(map[string]bool{"kept": true, "new": true}, src, map[string]*Counts{"new": own})
	if tb.Positions["kept"].Own != nil || tb.Positions["new"].Own != own {
		t.Errorf("own counts not replaced: %+v", tb.Positions)
	}

	// Another rating band invalidates every Lichess figure.
	tb.Sync(map[string]bool{"kept": true, "new": true}, Source{Ratings: "2000", Speeds: "blitz"}, nil)
	if got := tb.Missing(); !reflect.DeepEqual(got, []string{"kept", "new"}) || tb.Source.Ratings != "2000" {
		t.Errorf("after a source change Missing = %v, source %+v", got, tb.Source)
	}
}
