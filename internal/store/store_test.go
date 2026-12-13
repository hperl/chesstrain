package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
)

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sameCard(a, b srs.Card) bool {
	return a.Due.Equal(b.Due) && a.LastReview.Equal(b.LastReview) && a.Stability == b.Stability &&
		a.Difficulty == b.Difficulty && a.ScheduledDays == b.ScheduledDays && a.Reps == b.Reps &&
		a.Lapses == b.Lapses && a.State == b.State && a.RemainingSteps == b.RemainingSteps
}

func TestCardRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	k := rep.CardKey{Side: "white", Pos: "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -", Move: "d2d4"}
	c, log := srs.Grade(srs.NewCard(now), true, now)
	c.Due = c.Due.Truncate(time.Second)

	s := open(t, path)
	if err := s.SaveReview(k, c, log, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.Cards("white")
	if err != nil {
		t.Fatal(err)
	}
	if !sameCard(got[k], c) {
		t.Fatalf("loaded %+v, saved %+v", got[k], c)
	}
	s.Close()

	got, err = open(t, path).Cards("white")
	if err != nil {
		t.Fatal(err)
	}
	if got[k].State != fsrs.Learning || !got[k].Due.Equal(c.Due) {
		t.Fatalf("after reopen: %+v", got[k])
	}
	if other, _ := open(t, filepath.Join(t.TempDir(), "o.db")).Cards("black"); len(other) != 0 {
		t.Fatalf("fresh db has cards: %v", other)
	}
}

func TestIntroducedTodayRollover(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := open(t, filepath.Join(t.TempDir(), "t.db"))
	at := time.Date(2026, 12, 11, 23, 50, 0, 0, loc)
	for _, m := range []string{"d2d4", "c1f4"} {
		k := rep.CardKey{Side: "white", Pos: "p-" + m, Move: m}
		c, log := srs.Grade(srs.NewCard(at), true, at)
		if err := s.SaveReview(k, c, log, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		now  time.Time
		want int
	}{
		{time.Date(2026, 12, 11, 23, 55, 0, 0, loc), 2},
		{time.Date(2026, 12, 12, 0, 5, 0, 0, loc), 0},
	} {
		n, err := s.IntroducedToday("white", tc.now)
		if err != nil || n != tc.want {
			t.Errorf("IntroducedToday(%v) = %d, %v; want %d", tc.now, n, err, tc.want)
		}
	}
	if n, _ := s.IntroducedToday("black", at); n != 0 {
		t.Errorf("black introduced %d, want 0", n)
	}
}

func TestNewPerDayDefaultAndBounds(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "t.db"))
	if n, err := s.NewPerDay(); err != nil || n != 10 {
		t.Fatalf("default = %d, %v; want 10", n, err)
	}
	for _, bad := range []int{0, 101} {
		if err := s.SetNewPerDay(bad); err == nil {
			t.Errorf("SetNewPerDay(%d) accepted", bad)
		}
	}
	if err := s.SetNewPerDay(25); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.NewPerDay(); n != 25 {
		t.Fatalf("NewPerDay = %d, want 25", n)
	}
}

func TestSessionBlob(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "t.db"))
	if b, err := s.LoadSession(); err != nil || b != nil {
		t.Fatalf("empty: %q, %v", b, err)
	}
	for _, v := range []string{`{"a":1}`, `{"b":2}`} {
		if err := s.SaveSession([]byte(v)); err != nil {
			t.Fatal(err)
		}
		if b, _ := s.LoadSession(); string(b) != v {
			t.Fatalf("loaded %q, want %q", b, v)
		}
	}
	if err := s.ClearSession(); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.LoadSession(); b != nil {
		t.Fatalf("after clear: %q", b)
	}
}

func TestOpenCreatesFolder(t *testing.T) {
	open(t, filepath.Join(t.TempDir(), "a", "b", "trainer.db"))
}

func TestExtraNewToday(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	s := open(t, filepath.Join(t.TempDir(), "t.db"))
	evening := time.Date(2026, 12, 13, 23, 50, 0, 0, loc)
	extra := func(side rep.Side, at time.Time) int {
		t.Helper()
		n, err := s.ExtraNewToday(side, at)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := extra("white", evening); n != 0 {
		t.Fatalf("default extra = %d, want 0", n)
	}
	for range 2 {
		if err := s.AddExtraNew("white", evening, 10); err != nil {
			t.Fatal(err)
		}
	}
	if n := extra("white", evening); n != 20 {
		t.Errorf("after two batches: %d, want 20", n)
	}
	if n := extra("black", evening); n != 0 {
		t.Errorf("black got White's extra: %d", n)
	}
	// The extra lasts until local midnight; a batch on the next day starts from zero.
	morning := evening.Add(20 * time.Minute)
	if n := extra("white", morning); n != 0 {
		t.Errorf("next day: %d, want 0", n)
	}
	if err := s.AddExtraNew("white", morning, 5); err != nil {
		t.Fatal(err)
	}
	if n := extra("white", morning); n != 5 {
		t.Errorf("batch on the next day: %d, want 5", n)
	}
}
