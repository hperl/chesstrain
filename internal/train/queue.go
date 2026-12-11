package train

import (
	"time"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
)

// inScope reports whether a line belongs to the session (chapter -1 = the whole side).
func inScope(chapter int, l *rep.Line) bool { return chapter < 0 || l.Chapter == chapter }

// pick chooses the next line:
//  1. the most overdue due card; among the lines holding it, the one with the most due cards (study order on ties);
//  2. else, while today's new-card limit isn't reached, the first line in study order with an unseen card;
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
	for i := range r.Lines {
		if l := &r.Lines[i]; inScope(chapter, l) && unseenCount(r, l, cards) > 0 {
			return i
		}
	}
	return -1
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

func unseenCount(r *rep.Repertoire, l *rep.Line, cards map[rep.CardKey]srs.Card) int {
	n := 0
	for _, node := range l.Nodes {
		if node.Own {
			if _, ok := cards[node.Card(r.Side)]; !ok {
				n++
			}
		}
	}
	return n
}

// linesLeft estimates how many more lines the session holds after the current one: lines with a due card, plus
// lines with unseen cards until today's new-card limit would be used up.
func linesLeft(r *rep.Repertoire, chapter int, current string, cards map[rep.CardKey]srs.Card, newLeft int, now time.Time) int {
	left := 0
	seenNew := map[rep.CardKey]bool{}
	for i := range r.Lines {
		l := &r.Lines[i]
		if !inScope(chapter, l) || l.ID == current {
			continue
		}
		if dueCount(r, l, cards, now) > 0 {
			left++
			continue
		}
		if len(seenNew) >= newLeft {
			continue
		}
		fresh := false
		for _, node := range l.Nodes {
			if !node.Own {
				continue
			}
			k := node.Card(r.Side)
			if _, ok := cards[k]; !ok && !seenNew[k] {
				seenNew[k], fresh = true, true
			}
		}
		if fresh {
			left++
		}
	}
	return left
}
