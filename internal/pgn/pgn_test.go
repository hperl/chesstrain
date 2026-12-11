package pgn

import (
	"slices"
	"strings"
	"testing"

	"github.com/hperl/chesstrain/internal/fixture"
	"github.com/hperl/chesstrain/repertoire"
)

func sides() map[string][]byte {
	return map[string][]byte{"white": repertoire.White(), "black": repertoire.Black()}
}

func countNodes(ns []*Node) int {
	n := 0
	for _, c := range ns {
		n += 1 + countNodes(c.Children)
	}
	return n
}

func TestParseCounts(t *testing.T) {
	want := map[string][2]int{"white": {19, 3005}, "black": {20, 3717}}
	for side, data := range sides() {
		games, err := Parse(data)
		if err != nil {
			t.Fatalf("%s: %v", side, err)
		}
		nodes := 0
		for _, g := range games {
			nodes += countNodes(g.Moves)
		}
		if got := [2]int{len(games), nodes}; got != want[side] {
			t.Errorf("%s: got %d games / %d nodes, want %d / %d", side, got[0], got[1], want[side][0], want[side][1])
		}
	}
}

func TestParseParity(t *testing.T) {
	for side, data := range sides() {
		games, err := Parse(data)
		if err != nil {
			t.Fatalf("%s: %v", side, err)
		}
		fx := fixture.Load(t, side)
		if len(games) != len(fx.Chapters) {
			t.Fatalf("%s: %d games, fixture has %d", side, len(games), len(fx.Chapters))
		}
		for i, g := range games {
			ch := fx.Chapters[i]
			if g.Headers["Event"] != ch.Name {
				t.Fatalf("%s chapter %d: name %q, want %q", side, i, g.Headers["Event"], ch.Name)
			}
			var got []fixture.Node
			var walk func(ns []*Node, path []string)
			walk = func(ns []*Node, path []string) {
				for _, n := range ns {
					p := append(slices.Clone(path), n.SAN)
					nags := slices.Clone(n.NAGs)
					slices.Sort(nags)
					got = append(got, fixture.Node{Path: strings.Join(p, " "), NAGs: nags, Comment: n.Comment,
						Arrows: n.Arrows, Circles: n.Circles})
					walk(n.Children, p)
				}
			}
			walk(g.Moves, nil)
			if len(got) != len(ch.Nodes) {
				t.Fatalf("%s %q: %d nodes, fixture has %d", side, ch.Name, len(got), len(ch.Nodes))
			}
			for j, want := range ch.Nodes {
				have := got[j]
				if have.Path != want.Path || !slices.Equal(have.NAGs, want.NAGs) || have.Comment != want.Comment ||
					!slices.Equal(have.Arrows, want.Arrows) || !slices.Equal(have.Circles, want.Circles) {
					t.Fatalf("%s %q: first mismatch at %q\n got: %+v\nwant: %+v", side, ch.Name, want.Path, have, want)
				}
			}
		}
	}
}

func TestParseMultipleNAGs(t *testing.T) {
	games, err := Parse([]byte("[Event \"x\"]\n\n1. d4 $1 $18 *\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := games[0].Moves[0].NAGs; !slices.Equal(got, []int{1, 18}) {
		t.Fatalf("NAGs = %v, want [1 18]", got)
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{
		"[Event \"x\"]\n\n1. d4 ( 1. e4 *\n",
		"[Event \"x\"]\n\n1. d4 { unterminated *\n",
		"[Event \"x\"]\n\n1. d4 ) *\n",
	} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("no error for %q", in)
		}
	}
}
