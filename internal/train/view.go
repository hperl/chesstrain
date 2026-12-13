package train

import (
	"slices"
	"strings"
	"time"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
)

// Mode is what the board is waiting for.
type Mode string

const (
	ModeAuto    Mode = "auto"    // the next move plays by itself (opponent, or an own move that isn't due)
	ModeLearn   Mode = "learn"   // a new card: the move is shown, the user plays it
	ModeDrill   Mode = "drill"   // a due card: the user must find the move, no help
	ModeWrong   Mode = "wrong"   // the user missed: the move is shown until they play it
	ModeLineEnd Mode = "lineend" // the line is finished; the board stays on the final position
	ModeDone    Mode = "done"    // nothing left to train
	ModeReview  Mode = "review"  // stepping through the finished line with all annotations
)

// AnnotationsVisible is the user's rule: comments, arrows and highlights only while learning, after a wrong move,
// at the end of the line and when reviewing it. Never while drilling.
func AnnotationsVisible(m Mode) bool {
	return m == ModeLearn || m == ModeWrong || m == ModeLineEnd || m == ModeReview
}

// View is everything the page needs to draw the board and the panel.
type View struct {
	Seq                  int // pass back with Advance, Move and NextLine
	Side, ChapterName    string
	LineNo, LineCount    int
	FEN, Orientation     string
	LastMove             []string
	Dests                map[string][]string
	Ply                  int
	Shapes               []rep.Shape
	Comments             []string
	Symbol, Eval, Note   string
	Mode                 Mode
	AutoAdvance          bool
	Message              string
	ReviewPly, ReviewMax int
	Reviewed, Correct    int
	Learned              int
	More                 int // done: new cards LearnMore would add (0 = everything in scope is known)
}

// HomeView summarises both sides for the start page.
type HomeView struct{ Sides []SideSummary }

// SideSummary is one side's line on the start page.
type SideSummary struct {
	Side          rep.Side
	Due, NewToday int
	More          int // new cards a "learn more" request adds (0 = not offered: something to train, or all learned)
	Chapters      []ChapterProgress
}

// ChapterProgress counts a chapter's learned cards.
type ChapterProgress struct {
	Index   int
	Name    string
	Learned int
	Total   int
}

// Home computes the start page from each side's room for new cards today (newLeft, may be negative after a finished
// line overshot the limit). Stored cards that are no longer in the repertoire are ignored.
func Home(reps map[rep.Side]*rep.Repertoire, cards map[rep.Side]map[rep.CardKey]srs.Card,
	newLeft map[rep.Side]int, newPerDay int, now time.Time) HomeView {
	var h HomeView
	for _, side := range []rep.Side{"white", "black"} {
		r := reps[side]
		if r == nil {
			continue
		}
		stored := cards[side]
		sum := SideSummary{Side: side}
		unseen := 0
		for k := range r.CardLines {
			c, ok := stored[k]
			switch {
			case !ok:
				unseen++
			case srs.IsDue(c, now):
				sum.Due++
			}
		}
		sum.NewToday = max(0, min(newLeft[side], unseen))
		if sum.Due == 0 && sum.NewToday == 0 && unseen > 0 {
			sum.More = newPerDay
		}
		for _, ch := range r.Chapters {
			p := ChapterProgress{Index: ch.Index, Name: ch.Name, Total: len(ch.Cards)}
			for _, k := range ch.Cards {
				if c, ok := stored[k]; ok && srs.IsLearned(c) {
					p.Learned++
				}
			}
			sum.Chapters = append(sum.Chapters, p)
		}
		h.Sides = append(h.Sides, sum)
	}
	return h
}

var glyphs = map[int]string{
	1: "!", 2: "?", 3: "!!", 4: "??", 5: "!?", 6: "?!", 7: "□", 10: "=", 13: "∞", 14: "⩲", 15: "⩱", 16: "±",
	17: "∓", 18: "+−", 19: "−+", 22: "⨀", 32: "↑↑", 36: "↑", 40: "→", 44: "=∞", 132: "⇆", 138: "⊕", 140: "∆",
	146: "N",
}

func isEval(nag int) bool { return nag >= 10 && nag <= 19 }

// symbol joins a move's move-quality and plan glyphs.
func symbol(n *rep.Node) string {
	var out []string
	for _, nag := range n.NAGs {
		if g, ok := glyphs[nag]; ok && !isEval(nag) {
			out = append(out, g)
		}
	}
	return strings.Join(out, " ")
}

// eval returns a move's evaluation glyph, if any.
func eval(n *rep.Node) string {
	for _, nag := range n.NAGs {
		if isEval(nag) {
			return glyphs[nag]
		}
	}
	return ""
}

// isNote reports whether a leaf comment points elsewhere instead of explaining the position.
func isNote(c string) bool {
	return strings.HasPrefix(c, "Transposes") || strings.HasPrefix(c, "Continues")
}

func squares(uci string) []string {
	if len(uci) < 4 {
		return nil
	}
	return []string{uci[0:2], uci[2:4]}
}

func appendComment(cs []string, c string) []string {
	if c == "" {
		return cs
	}
	return append(cs, c)
}

func withShapes(dst []rep.Shape, src []rep.Shape) []rep.Shape {
	return append(dst, slices.Clone(src)...)
}
