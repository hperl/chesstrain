package rep

import (
	"math"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/hperl/chesstrain/internal/fixture"
	"github.com/hperl/chesstrain/repertoire"
)

func load(t *testing.T, side Side, data []byte) *Repertoire {
	t.Helper()
	r, err := Load(side, data)
	if err != nil {
		t.Fatalf("Load(%s): %v", side, err)
	}
	return r
}

func TestLoadCounts(t *testing.T) {
	for _, tc := range []struct {
		side                   Side
		data                   []byte
		chapters, lines, cards int
	}{
		{"white", repertoire.White(), 19, 342, 1335},
		{"black", repertoire.Black(), 20, 373, 1694},
	} {
		r := load(t, tc.side, tc.data)
		if len(r.Chapters) != tc.chapters || len(r.Lines) != tc.lines || len(r.CardLines) != tc.cards {
			t.Errorf("%s: %d chapters, %d lines, %d cards; want %d, %d, %d", tc.side,
				len(r.Chapters), len(r.Lines), len(r.CardLines), tc.chapters, tc.lines, tc.cards)
		}
	}
}

func TestLoadParity(t *testing.T) {
	for side, data := range map[Side][]byte{"white": repertoire.White(), "black": repertoire.Black()} {
		r := load(t, side, data)
		fx := fixture.Load(t, string(side))
		for i, ch := range r.Chapters {
			var got []*Node
			var walk func([]*Node)
			walk = func(ns []*Node) {
				for _, n := range ns {
					got = append(got, n)
					walk(n.Children)
				}
			}
			walk(ch.Moves)
			want := fx.Chapters[i].Nodes
			if len(got) != len(want) {
				t.Fatalf("%s %q: %d nodes, want %d", side, ch.Name, len(got), len(want))
			}
			for j, n := range got {
				w := want[j]
				if n.UCI != w.UCI || PositionKey(n.FEN, true) != w.Key || n.KeyBefore != w.KeyBefore {
					t.Fatalf("%s %q at %q: uci %s key %q before %q; want %s %q %q", side, ch.Name, w.Path,
						n.UCI, PositionKey(n.FEN, true), n.KeyBefore, w.UCI, w.Key, w.KeyBefore)
				}
			}
		}
	}
}

func TestLineIDStableAcrossComments(t *testing.T) {
	data, err := os.ReadFile("testdata/mini.pgn")
	if err != nil {
		t.Fatal(err)
	}
	changed := regexp.MustCompile(`\{[^}]*\}`).ReplaceAll(data, []byte("{ Rewritten. [%cal Ra1a8] }"))
	a, b := load(t, "white", data), load(t, "white", changed)
	var idsA, idsB []string
	for i := range a.Lines {
		idsA, idsB = append(idsA, a.Lines[i].ID), append(idsB, b.Lines[i].ID)
	}
	if !slices.Equal(idsA, idsB) || len(a.CardLines) != len(b.CardLines) {
		t.Fatalf("line IDs or cards changed: %v vs %v", idsA, idsB)
	}
	for k := range a.CardLines {
		if _, ok := b.CardLines[k]; !ok {
			t.Fatalf("card %v missing after comment change", k)
		}
	}
	if len(a.Lines) != 3 || len(a.CardLines) != 6 {
		t.Fatalf("mini: %d lines, %d cards; want 3, 6", len(a.Lines), len(a.CardLines))
	}
}

func TestConflictRejected(t *testing.T) {
	pgn := "[Event \"A\"]\n\n1. d4 d5 *\n\n[Event \"B\"]\n\n1. e4 e5 *\n"
	if _, err := Load("white", []byte(pgn)); err == nil {
		t.Fatal("expected an error: the start position expects both d4 and e4")
	}
}

func TestLegalDests(t *testing.T) {
	d := LegalDests(StartFEN())
	if !slices.Equal(d["e2"], []string{"e3", "e4"}) || !slices.Equal(d["g1"], []string{"f3", "h3"}) {
		t.Fatalf("dests e2=%v g1=%v", d["e2"], d["g1"])
	}
}

func TestSetReach(t *testing.T) {
	data, err := os.ReadFile("testdata/mini.pgn")
	if err != nil {
		t.Fatal(err)
	}
	r := load(t, "white", data)
	probs := map[string]float64{"d7d5": 0.5, "g8f6": 0.4, "c7c5": 0.2} // e6, Nc6 and g6 have no data
	r.SetReach(func(_, uci string) (float64, bool) {
		p, ok := probs[uci]
		return p, ok
	})
	main, side, b := r.Lines[0].Nodes, r.Lines[1].Nodes, r.Lines[2].Nodes
	for _, c := range []struct {
		name string
		n    *Node
		want float64
	}{
		{"1.d4 (own move, always played)", main[0], 1},
		{"1...d5", main[1], 0.5},
		{"2.Bf4", main[2], 0.5},
		{"2...Nf6 after 1...d5", main[3], 0.5 * 0.4},
		{"2...c5", side[3], 0.5 * 0.2},
		{"3...e6 (no data, only reply)", main[5], 0.5 * 0.4},
		{"1...Nf6 in Mini B", b[1], 0.4},
		{"2...g6 (no data, only reply)", b[3], 0.4},
	} {
		if math.Abs(c.n.Reach-c.want) > 1e-9 {
			t.Errorf("%s: Reach = %v, want %v", c.name, c.n.Reach, c.want)
		}
	}

	// Without data anywhere, the parent's reach is split among the repertoire's replies.
	r.SetReach(func(string, string) (float64, bool) { return 0, false })
	if main[3].Reach != 0.5 || side[3].Reach != 0.5 {
		t.Errorf("even split: Nf6 %v, c5 %v; want 0.5 each", main[3].Reach, side[3].Reach)
	}
}
