package train

import (
	"slices"
	"time"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
)

// inScope reports whether a line belongs to the session (chapter -1 = the whole side).
func inScope(chapter int, l *rep.Line) bool { return chapter < 0 || l.Chapter == chapter }

// pick chooses the next line:
//  1. the most overdue due card; among the lines holding it, the one with the most due cards (study order on ties);
//  2. else, while today's new-card limit isn't reached, the line with an unseen card that is most likely to come up
//     in a game (see nextNew);
//  3. else none (-1).
//
// A line chosen for its due card may still introduce new cards; the daily limit may be overshot to finish it.
func pick(r *rep.Repertoire, chapter int, cards map[rep.CardKey]srs.Card, newLeft int, now time.Time) int {
	var best rep.CardKey
	var bestDue time.Time
	found := false
	for i := range r.Lines {
		l := &r.Lines[i]
		if !inScope(chapter, l) {
			continue
		}
		for _, n := range l.Nodes {
			if !n.Own {
				continue
			}
			k := n.Card(r.Side)
			if c, ok := cards[k]; ok && srs.IsDue(c, now) && (!found || c.Due.Before(bestDue)) {
				best, bestDue, found = k, c.Due, true
			}
		}
	}
	if found {
		pickIdx, most := -1, 0
		for _, i := range r.CardLines[best] {
			if l := &r.Lines[i]; inScope(chapter, l) {
				if d := dueCount(r, l, cards, now); d > most {
					pickIdx, most = i, d
				}
			}
		}
		return pickIdx
	}
	if newLeft <= 0 {
		return -1
	}
	return nextNew(r, func(l *rep.Line) bool { return inScope(chapter, l) }, func(k rep.CardKey) bool {
		_, seen := cards[k]
		return !seen
	})
}

// nextNew returns the index of the line to learn next among those include accepts: the one whose new cards sit in the
// positions most likely to come up in a game. Lines are compared by the reach of their first new card, then their
// second, and so on; a line that runs out of new cards first loses, and full ties keep study order. Without
// frequency data every Reach is 0, which leaves study order. -1 if no line holds a new card.
func nextNew(r *rep.Repertoire, include func(*rep.Line) bool, isNew func(rep.CardKey) bool) int {
	best := -1
	var bestReach, reach []float64
	for i := range r.Lines {
		l := &r.Lines[i]
		if !include(l) {
			continue
		}
		reach = reach[:0]
		for _, n := range l.Nodes {
			if n.Own && isNew(n.Card(r.Side)) {
				reach = append(reach, n.Reach)
			}
		}
		if len(reach) > 0 && (best < 0 || slices.Compare(reach, bestReach) > 0) {
			best, bestReach = i, append(bestReach[:0], reach...)
		}
	}
	return best
}

func dueCount(r *rep.Repertoire, l *rep.Line, cards map[rep.CardKey]srs.Card, now time.Time) int {
	n := 0
	for _, node := range l.Nodes {
		if node.Own {
			if c, ok := cards[node.Card(r.Side)]; ok && srs.IsDue(c, now) {
				n++
			}
		}
	}
	return n
}

// linesLeft estimates how many more lines the session holds after the current one. Due cards are covered greedily
// (the line with the most uncovered due cards first, as pick does), since one line clears every due card on it;
// then lines with unseen cards follow, in the order pick takes them, until today's new-card limit would be used up.
func linesLeft(r *rep.Repertoire, chapter int, current string, cards map[rep.CardKey]srs.Card, newLeft int, now time.Time) int {
	var scope []*rep.Line
	uncovered := map[rep.CardKey]bool{}
	seenNew := map[rep.CardKey]bool{}
	for i := range r.Lines {
		l := &r.Lines[i]
		if !inScope(chapter, l) {
			continue
		}
		for _, node := range l.Nodes {
			if !node.Own {
				continue
			}
			k := node.Card(r.Side)
			c, ok := cards[k]
			switch {
			case l.ID == current:
				seenNew[k] = !ok || seenNew[k]
			case ok && srs.IsDue(c, now):
				uncovered[k] = true
			}
		}
		if l.ID != current {
			scope = append(scope, l)
		}
	}
	// The current line clears its own due cards.
	if l := findLine(r, current); l != nil {
		for _, node := range l.Nodes {
			if node.Own {
				delete(uncovered, node.Card(r.Side))
			}
		}
	}
	left := 0
	for len(uncovered) > 0 {
		var best *rep.Line
		most := 0
		for _, l := range scope {
			n := 0
			for _, node := range l.Nodes {
				if node.Own && uncovered[node.Card(r.Side)] {
					n++
				}
			}
			if n > most {
				best, most = l, n
			}
		}
		if best == nil {
			break
		}
		for _, node := range best.Nodes {
			if node.Own {
				delete(uncovered, node.Card(r.Side))
			}
		}
		left++
	}
	newCount := 0
	for k, unseen := range seenNew {
		if unseen {
			newCount++
		} else {
			delete(seenNew, k)
		}
	}
	isNew := func(k rep.CardKey) bool {
		_, ok := cards[k]
		return !ok && !seenNew[k]
	}
	include := func(l *rep.Line) bool { return inScope(chapter, l) && l.ID != current }
	for newCount < newLeft {
		i := nextNew(r, include, isNew)
		if i < 0 {
			break
		}
		for _, node := range r.Lines[i].Nodes {
			if k := node.Card(r.Side); node.Own && isNew(k) {
				seenNew[k] = true
				newCount++
			}
		}
		left++
	}
	return left
}

func findLine(r *rep.Repertoire, id string) *rep.Line {
	for i := range r.Lines {
		if r.Lines[i].ID == id {
			return &r.Lines[i]
		}
	}
	return nil
}
