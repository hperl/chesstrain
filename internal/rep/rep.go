// Package rep turns a parsed repertoire into what the trainer works with: a move tree with positions, the cards
// (positions where the study side must find a move) and the lines (paths from the chapter start to a leaf).
package rep

import (
	"fmt"
	"strings"

	"github.com/corentings/chess/v2"

	"github.com/hperl/chesstrain/internal/pgn"
)

// Side is the colour a repertoire is played with: "white" or "black".
type Side string

// Shape is an arrow (Dest set) or a highlighted square (Dest empty), with a chessground brush name.
type Shape struct {
	Brush string `json:"brush"`
	Orig  string `json:"orig"`
	Dest  string `json:"dest,omitempty"`
}

// Node is one move of the repertoire.
type Node struct {
	SAN, UCI  string
	Ply       int    // 1-based ply index from the start
	Own       bool   // made by the study side
	KeyBefore string // position key before this move
	FEN       string // full FEN after the move
	Comment   string
	Shapes    []Shape // arrows, then circles
	NAGs      []int
	Parent    *Node // nil for first moves
	Children  []*Node
	Reach     float64 // share of games reaching the position after this move; see SetReach (0 without data)
}

// CardKey identifies a card: the position before the move and the expected move.
type CardKey struct {
	Side Side
	Pos  string
	Move string
}

// Line is a path from a chapter's first move to a leaf.
type Line struct {
	ID      string // "<chapter>:<uci uci ...>", stable across comment changes
	Chapter int
	Nodes   []*Node
}

// Chapter is one study chapter.
type Chapter struct {
	Index int
	Name  string
	Moves []*Node
	Cards []CardKey // unique cards in this chapter, in study order
}

// Repertoire is one side's whole study.
type Repertoire struct {
	Side      Side
	Chapters  []Chapter
	Lines     []Line            // study order
	CardLines map[CardKey][]int // indexes into Lines
}

var brushes = map[byte]string{'G': "green", 'R': "red", 'Y': "yellow", 'B': "blue"}

// Load parses data and builds the repertoire for side.
func Load(side Side, data []byte) (*Repertoire, error) {
	games, err := pgn.Parse(data)
	if err != nil {
		return nil, err
	}
	own := chess.White
	if side == "black" {
		own = chess.Black
	}
	r := &Repertoire{Side: side, CardLines: map[CardKey][]int{}}
	expected := map[string]string{} // position key → expected move, to reject conflicts
	for i, g := range games {
		ch := Chapter{Index: i, Name: g.Headers["Event"]}
		moves, err := build(g.Moves, chess.StartingPosition(), nil, 1, own)
		if err != nil {
			return nil, fmt.Errorf("chapter %q: %w", ch.Name, err)
		}
		ch.Moves = moves
		seen := map[CardKey]bool{}
		var paths func(ns []*Node, path []*Node)
		paths = func(ns []*Node, path []*Node) {
			for _, n := range ns {
				p := append(append([]*Node(nil), path...), n)
				if n.Own {
					if m, ok := expected[n.KeyBefore]; ok && m != n.UCI {
						err = fmt.Errorf("position %q expects both %s and %s", n.KeyBefore, m, n.UCI)
					}
					expected[n.KeyBefore] = n.UCI
					if k := n.Card(side); !seen[k] {
						seen[k] = true
						ch.Cards = append(ch.Cards, k)
					}
				}
				if len(n.Children) == 0 {
					r.addLine(i, p)
				}
				paths(n.Children, p)
			}
		}
		paths(moves, nil)
		if err != nil {
			return nil, fmt.Errorf("chapter %q: %w", ch.Name, err)
		}
		r.Chapters = append(r.Chapters, ch)
	}
	return r, nil
}

func (r *Repertoire) addLine(chapter int, nodes []*Node) {
	ucis := make([]string, len(nodes))
	for i, n := range nodes {
		ucis[i] = n.UCI
	}
	idx := len(r.Lines)
	r.Lines = append(r.Lines, Line{ID: fmt.Sprintf("%d:%s", chapter, strings.Join(ucis, " ")), Chapter: chapter, Nodes: nodes})
	seen := map[CardKey]bool{}
	for _, n := range nodes {
		if n.Own {
			if k := n.Card(r.Side); !seen[k] {
				seen[k] = true
				r.CardLines[k] = append(r.CardLines[k], idx)
			}
		}
	}
}

func build(ps []*pgn.Node, pos *chess.Position, parent *Node, ply int, own chess.Color) ([]*Node, error) {
	var out []*Node
	for _, p := range ps {
		m, err := chess.AlgebraicNotation{}.Decode(pos, p.SAN)
		if err != nil {
			return nil, fmt.Errorf("ply %d %s: %w", ply, p.SAN, err)
		}
		next := pos.Update(m)
		n := &Node{
			SAN:       p.SAN,
			UCI:       chess.UCINotation{}.Encode(pos, m),
			Ply:       ply,
			Own:       pos.Turn() == own,
			KeyBefore: PositionKey(pos.String(), true),
			FEN:       next.String(),
			Comment:   p.Comment,
			NAGs:      p.NAGs,
			Parent:    parent,
		}
		for _, a := range p.Arrows {
			if len(a) == 5 {
				n.Shapes = append(n.Shapes, Shape{Brush: brushes[a[0]], Orig: a[1:3], Dest: a[3:5]})
			}
		}
		for _, c := range p.Circles {
			if len(c) == 3 {
				n.Shapes = append(n.Shapes, Shape{Brush: brushes[c[0]], Orig: c[1:3]})
			}
		}
		if n.Children, err = build(p.Children, next, n, ply+1, own); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// SetReach sets every node's Reach from prob, the share of games in which the opponent plays a move (UCI) from a
// position key. Own moves are always played. Where prob has no data, the reach is split evenly among the
// repertoire's replies.
func (r *Repertoire) SetReach(prob func(pos, uci string) (float64, bool)) {
	var walk func(ns []*Node, reach float64)
	walk = func(ns []*Node, reach float64) {
		for _, n := range ns {
			n.Reach = reach
			if !n.Own {
				if p, ok := prob(n.KeyBefore, n.UCI); ok {
					n.Reach = reach * p
				} else {
					n.Reach = reach / float64(len(ns))
				}
			}
			walk(n.Children, n.Reach)
		}
	}
	for _, ch := range r.Chapters {
		walk(ch.Moves, 1)
	}
}

// Card returns the card this move answers. Only meaningful when n.Own.
func (n *Node) Card(side Side) CardKey {
	return CardKey{Side: side, Pos: n.KeyBefore, Move: n.UCI}
}
