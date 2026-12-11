package srs

import (
	"testing"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"
)

var t0 = time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)

func TestLearnThenRecall(t *testing.T) {
	c, _ := Grade(NewCard(t0), true, t0) // learn presentation
	if c.State != fsrs.Learning {
		t.Fatalf("after learn: state %v, want Learning", c.State)
	}
	if !IsDue(c, t0.Add(LearnAhead)) || IsLearned(c) {
		t.Fatalf("after learn: due %v not within %v, or already learned", c.Due, LearnAhead)
	}
	c, _ = Grade(c, true, c.Due) // the one recall without hint
	if !IsLearned(c) {
		t.Fatalf("after recall: state %v, want Review", c.State)
	}
	if c.Due.Sub(t0) < 24*time.Hour {
		t.Fatalf("after recall: due %v, want at least a day later", c.Due)
	}
}

func TestLapse(t *testing.T) {
	c, _ := Grade(NewCard(t0), true, t0)
	c, _ = Grade(c, true, c.Due)
	now := c.Due
	c, log := Grade(c, false, now)
	if c.State != fsrs.Relearning || c.Lapses != 1 || log.Rating != fsrs.Again {
		t.Fatalf("after lapse: state %v lapses %d rating %v", c.State, c.Lapses, log.Rating)
	}
	if !IsDue(c, now.Add(LearnAhead)) {
		t.Fatalf("relearning card due %v, not within %v of %v", c.Due, LearnAhead, now)
	}
}

func TestNewNotDue(t *testing.T) {
	if IsDue(NewCard(t0), t0) {
		t.Fatal("a new card must not count as due")
	}
}
