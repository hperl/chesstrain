// Package srs schedules cards with FSRS. A card is learned once (shown with its hint), recalled once without the
// hint a few minutes later, and from then on reviewed at FSRS intervals.
package srs

import (
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

// Card is the FSRS card state stored per repertoire move.
type Card = fsrs.Card

// LearnAhead lets cards in (re)learning count as due a little early, so a short session can finish them.
const LearnAhead = 20 * time.Minute

var scheduler = func() *fsrs.FSRS {
	p := fsrs.DefaultParam()
	p.EnableShortTerm = true
	p.EnableFuzz = true
	return fsrs.NewFSRS(p)
}()

// NewCard returns an unseen card.
func NewCard(now time.Time) Card { return fsrs.NewCard(now) }

// Grade records one answer: correct is rated Good, wrong is rated Again.
func Grade(c Card, correct bool, now time.Time) (Card, fsrs.ReviewLog) {
	rating := fsrs.Again
	if correct {
		rating = fsrs.Good
	}
	info, err := scheduler.Next(c, now, rating)
	if err != nil {
		// Only invalid input fails (a review dated before the last one, e.g. after a clock change). Treat the
		// answer as given at the last review instead of losing it.
		info, err = scheduler.Next(c, c.LastReview, rating)
		if err != nil {
			return c, fsrs.ReviewLog{Rating: rating, Review: now, State: c.State}
		}
	}
	return info.Card, info.ReviewLog
}

// IsDue reports whether c should be asked now. New cards are never due; they are introduced separately.
func IsDue(c Card, now time.Time) bool {
	switch c.State {
	case fsrs.New:
		return false
	case fsrs.Learning, fsrs.Relearning:
		return !c.Due.After(now.Add(LearnAhead))
	default:
		return !c.Due.After(now)
	}
}

// IsLearned reports whether c has graduated to review.
func IsLearned(c Card) bool { return c.State == fsrs.Review }
