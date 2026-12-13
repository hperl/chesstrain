package train

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
	"github.com/hperl/chesstrain/internal/store"
	"github.com/hperl/chesstrain/repertoire"
)

// mini.pgn (White): line 0 = d4 d5 Bf4 Nf6 e3 e6 Nf3 $16, line 1 = d4 d5 Bf4 c5 e3 Nc6 $14 (both "Mini A"),
// line 2 = d4 Nf6 Bf4 g6 ("Mini B").

type fixture struct {
	t   *testing.T
	e   *Engine
	r   *rep.Repertoire
	s   *store.Store
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	data, err := os.ReadFile("../rep/testdata/mini.pgn")
	if err != nil {
		t.Fatal(err)
	}
	r, err := rep.Load("white", data)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f := &fixture{t: t, r: r, s: s, now: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	f.e = &Engine{Reps: map[rep.Side]*rep.Repertoire{"white": r}, Store: s, Now: func() time.Time { return f.now }}
	return f
}

func (f *fixture) card(line, ply int) rep.CardKey { return f.r.Lines[line].Nodes[ply].Card("white") }

// known stores the card as learned, due at f.now+dueIn.
func (f *fixture) known(t *testing.T, k rep.CardKey, dueIn time.Duration) {
	t.Helper()
	c := srs.Card{Due: f.now.Add(dueIn), Stability: 5, Difficulty: 5, ScheduledDays: 5, Reps: 3,
		State: fsrs.Review, LastReview: f.now.Add(-5 * 24 * time.Hour)}
	if err := f.s.SaveReview(k, c, fsrs.ReviewLog{Rating: fsrs.Good, Review: f.now.Add(-5 * 24 * time.Hour)}, false); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) allKnown(t *testing.T, dueIn time.Duration, except ...rep.CardKey) {
	t.Helper()
	for k := range f.r.CardLines {
		if !slices.Contains(except, k) {
			f.known(t, k, dueIn)
		}
	}
}

func (f *fixture) stored(t *testing.T, k rep.CardKey) (srs.Card, bool) {
	t.Helper()
	cards, err := f.s.Cards("white")
	if err != nil {
		t.Fatal(err)
	}
	c, ok := cards[k]
	return c, ok
}

// expected returns the move the current line wants at the current ply.
func (f *fixture) expected(t *testing.T) string {
	t.Helper()
	s, err := f.e.load()
	if err != nil || s == nil {
		t.Fatalf("no session: %v", err)
	}
	_, line := f.e.line(s)
	return line.Nodes[s.Ply].UCI
}

// seq is the current session's sequence number, for calls made from an up-to-date view.
func (f *fixture) seq() int {
	f.t.Helper()
	s, err := f.e.load()
	if err != nil || s == nil {
		f.t.Fatalf("no session: %v", err)
	}
	return s.Seq
}

func (f *fixture) must(v View, err error) View {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

// play answers every question correctly until the line ends, calling check on each view.
func (f *fixture) play(t *testing.T, v View, check func(View)) View {
	t.Helper()
	for range 100 {
		if check != nil {
			check(v)
		}
		switch v.Mode {
		case ModeLearn, ModeDrill, ModeWrong:
			v = f.must(f.e.Move(v.Seq, f.expected(t)))
		case ModeAuto:
			v = f.must(f.e.Advance(v.Seq))
		default:
			return v
		}
	}
	t.Fatal("line did not end")
	return v
}

func hasShape(v View, s rep.Shape) bool { return slices.Contains(v.Shapes, s) }

func TestAnnotationRule(t *testing.T) {
	for _, m := range []Mode{ModeAuto, ModeLearn, ModeDrill, ModeWrong, ModeLineEnd, ModeDone, ModeReview} {
		want := m == ModeLearn || m == ModeWrong || m == ModeLineEnd || m == ModeReview
		if AnnotationsVisible(m) != want {
			t.Errorf("AnnotationsVisible(%s) = %v, want %v", m, !want, want)
		}
	}
}

func TestDrillHidesEverything(t *testing.T) {
	f := newFixture(t)
	f.allKnown(t, -time.Hour)
	v := f.must(f.e.Start("white", -1))
	drills, symbol := 0, false
	end := f.play(t, v, func(v View) {
		switch v.Mode {
		case ModeDrill, ModeAuto:
			if v.Mode == ModeDrill {
				drills++
			}
			if len(v.Comments) > 0 || len(v.Shapes) > 0 {
				t.Errorf("%s view at ply %d shows annotations: %v %v", v.Mode, v.Ply, v.Comments, v.Shapes)
			}
			if v.Symbol == "!" {
				symbol = true
			}
		}
	})
	if end.Mode != ModeLineEnd || drills != 4 || !symbol {
		t.Fatalf("end mode %s, %d drills, saw ! = %v; want lineend, 4, true", end.Mode, drills, symbol)
	}
}

func TestLearnShowsHintAndAnnotations(t *testing.T) {
	f := newFixture(t)
	v := f.must(f.e.Start("white", -1))
	if v.Mode != ModeLearn || !hasShape(v, rep.Shape{Brush: "paleBlue", Orig: "d2", Dest: "d4"}) ||
		!hasShape(v, rep.Shape{Brush: "green", Orig: "c1", Dest: "f4"}) || !slices.Contains(v.Comments, "Own comment d4.") {
		t.Fatalf("first learn view: %+v", v)
	}
	if len(v.Dests["d2"]) == 0 {
		t.Fatalf("learn view has no legal moves: %v", v.Dests)
	}
	v = f.must(f.e.Move(f.seq(), "d2d4"))
	v = f.must(f.e.Advance(v.Seq)) // 1...d5
	if v.Mode != ModeLearn || v.Ply != 2 {
		t.Fatalf("at Bf4: mode %s ply %d", v.Mode, v.Ply)
	}
	for _, s := range []rep.Shape{{Brush: "paleBlue", Orig: "c1", Dest: "f4"}, {Brush: "red", Orig: "f4"},
		{Brush: "green", Orig: "b1", Dest: "c3"}, {Brush: "red", Orig: "e2", Dest: "e3"}} {
		if !hasShape(v, s) {
			t.Errorf("missing shape %+v in %+v", s, v.Shapes)
		}
	}
	if !slices.Equal(v.Comments, []string{"Opp comment d5.", "Bishop out."}) || v.Symbol != "!" {
		t.Fatalf("comments %q symbol %q", v.Comments, v.Symbol)
	}
}

func TestWrongMoveOneGuess(t *testing.T) {
	f := newFixture(t)
	f.allKnown(t, -time.Hour)
	k := f.card(0, 0)
	v := f.must(f.e.Start("white", -1))
	if v.Mode != ModeDrill {
		t.Fatalf("start mode %s", v.Mode)
	}
	v = f.must(f.e.Move(v.Seq, "e2e4"))
	if v.Mode != ModeWrong || v.Message == "" || v.Ply != 0 ||
		!hasShape(v, rep.Shape{Brush: "paleBlue", Orig: "d2", Dest: "d4"}) ||
		!hasShape(v, rep.Shape{Brush: "green", Orig: "c1", Dest: "f4"}) || !slices.Contains(v.Comments, "Own comment d4.") {
		t.Fatalf("wrong view: %+v", v)
	}
	c1, _ := f.stored(t, k)
	if c1.State != fsrs.Relearning || c1.Lapses != 1 {
		t.Fatalf("after wrong: %+v", c1)
	}
	f.must(f.e.Move(f.seq(), "g1f3"))
	if c2, _ := f.stored(t, k); c2.Reps != c1.Reps || c2.Lapses != 1 {
		t.Fatalf("second wrong move graded again: %+v", c2)
	}
	v = f.must(f.e.Move(f.seq(), "d2d4"))
	if v.Mode != ModeAuto || v.Ply != 1 || len(v.Shapes) > 0 {
		t.Fatalf("after the right move: %+v", v)
	}
	if c3, _ := f.stored(t, k); c3.Reps != c1.Reps {
		t.Fatalf("right move after a wrong one was graded: %+v", c3)
	}
}

func TestLineEndPauses(t *testing.T) {
	f := newFixture(t)
	end := f.play(t, f.must(f.e.Start("white", -1)), nil)
	if end.Mode != ModeLineEnd || end.Eval != "±" || end.Ply != 7 {
		t.Fatalf("line end: %+v", end)
	}
	if v := f.must(f.e.Advance(end.Seq)); !reflect.DeepEqual(v, end) {
		t.Fatalf("Advance moved past the line end: %+v", v)
	}
	if v := f.must(f.e.Current()); !reflect.DeepEqual(v, end) {
		t.Fatalf("Current differs at line end: %+v", v)
	}
	if v := f.must(f.e.NextLine(end.Seq)); v.Mode == ModeLineEnd || v.Ply != 0 || v.LineNo != 2 {
		t.Fatalf("NextLine: %+v", v)
	}
}

func TestLineEndNote(t *testing.T) {
	f := newFixture(t)
	f.allKnown(t, 5*24*time.Hour, f.card(2, 2)) // only Mini B's Bf4 is new
	v := f.must(f.e.Start("white", -1))
	end := f.play(t, v, nil)
	if end.ChapterName != "Mini B" || end.Note != "Transposes to the line above." || len(end.Comments) != 0 ||
		!hasShape(end, rep.Shape{Brush: "green", Orig: "e2", Dest: "e3"}) {
		t.Fatalf("line end: %+v", end)
	}
}

func TestQueueOrder(t *testing.T) {
	f := newFixture(t)
	f.known(t, f.card(2, 2), -time.Hour) // Mini B's Bf4 is overdue, everything else new
	if v := f.must(f.e.Start("white", -1)); v.ChapterName != "Mini B" {
		t.Fatalf("overdue line not first: %+v", v)
	}

	g := newFixture(t)
	for _, k := range []rep.CardKey{g.card(0, 0), g.card(0, 2), g.card(0, 4), g.card(0, 6)} {
		g.known(t, k, 5*24*time.Hour) // line 0 fully known, lines 1 and 2 hold new cards
	}
	g.must(g.e.Start("white", -1))
	s, _ := g.e.load()
	if s.LineID != g.r.Lines[1].ID {
		t.Fatalf("new lines out of study order: got %q, want %q", s.LineID, g.r.Lines[1].ID)
	}
}

// Frequency data for the mini lines: line 0 reaches 1...d5 0.3, 2...Nf6 0.12; line 1 1...d5 0.3, 2...c5 0.18; line 2
// 1...Nf6 0.6, 2...g6 0.006.
func (f *fixture) setReach() {
	probs := map[*rep.Node]float64{
		f.r.Lines[0].Nodes[1]: 0.3,  // 1...d5
		f.r.Lines[0].Nodes[3]: 0.4,  // 2...Nf6
		f.r.Lines[1].Nodes[3]: 0.6,  // 2...c5
		f.r.Lines[2].Nodes[1]: 0.6,  // 1...Nf6
		f.r.Lines[2].Nodes[3]: 0.01, // 2...g6
	}
	byMove := map[[2]string]float64{}
	for n, p := range probs {
		byMove[[2]string{n.KeyBefore, n.UCI}] = p
	}
	f.r.SetReach(func(pos, uci string) (float64, bool) {
		p, ok := byMove[[2]string{pos, uci}]
		return p, ok
	})
}

func TestNewLinesMostLikelyFirst(t *testing.T) {
	// Every line starts with the unseen 1.d4, so the second new position decides: 2.Bf4 after 1...Nf6 (0.6) beats
	// 2.Bf4 after 1...d5 (0.3), although line 2 is short and ends in a rare position.
	f := newFixture(t)
	f.setReach()
	f.must(f.e.Start("white", -1))
	if s, _ := f.e.load(); s.LineID != f.r.Lines[2].ID {
		t.Fatalf("first new line: got %q, want %q", s.LineID, f.r.Lines[2].ID)
	}

	// With line 2 known, lines 0 and 1 share 2.Bf4 after 1...d5; then 3.e3 after 2...c5 (0.18) beats 3.e3 after
	// 2...Nf6 (0.12).
	g := newFixture(t)
	g.setReach()
	g.known(t, g.card(2, 0), 5*24*time.Hour)
	g.known(t, g.card(2, 2), 5*24*time.Hour)
	g.must(g.e.Start("white", -1))
	if s, _ := g.e.load(); s.LineID != g.r.Lines[1].ID {
		t.Fatalf("next new line: got %q, want %q", s.LineID, g.r.Lines[1].ID)
	}
}

func TestNewCap(t *testing.T) {
	f := newFixture(t)
	if err := f.s.SetNewPerDay(1); err != nil {
		t.Fatal(err)
	}
	f.allKnown(t, 5*24*time.Hour, f.card(0, 6), f.card(1, 4), f.card(2, 2)) // three new cards
	end := f.play(t, f.must(f.e.Start("white", -1)), nil)                   // learns Nf3
	if end.Mode != ModeLineEnd {
		t.Fatalf("first line: %+v", end)
	}
	f.now = f.now.Add(10 * time.Minute)
	v := f.must(f.e.NextLine(end.Seq)) // the recall of Nf3 is due
	s, _ := f.e.load()
	if s.LineID != f.r.Lines[0].ID {
		t.Fatalf("recall line: %q", s.LineID)
	}
	f.play(t, v, nil)
	if v := f.must(f.e.NextLine(f.seq())); v.Mode != ModeDone || v.Learned != 1 || v.Reviewed != 1 || v.Correct != 1 {
		t.Fatalf("cap reached and nothing due, want done with summary: %+v", v)
	}
}

func TestRecallAfterLearn(t *testing.T) {
	f := newFixture(t)
	f.play(t, f.must(f.e.Start("white", -1)), nil)
	f.now = f.now.Add(10 * time.Minute)
	if v := f.must(f.e.NextLine(f.seq())); v.Mode != ModeDrill || v.Ply != 0 {
		t.Fatalf("learned card did not come back as drill: %+v", v)
	}
}

func TestAutoPlaysKnownMoves(t *testing.T) {
	f := newFixture(t)
	f.allKnown(t, 5*24*time.Hour, f.card(0, 6))
	v := f.must(f.e.Start("white", -1))
	if v.Mode != ModeAuto || !v.AutoAdvance {
		t.Fatalf("known first move not auto-played: %+v", v)
	}
	learned := false
	f.play(t, v, func(v View) {
		if v.Mode == ModeDrill {
			t.Errorf("drill stop at ply %d for a card that is not due", v.Ply)
		}
		if v.Mode == ModeLearn {
			learned = v.Ply == 6
		}
	})
	if !learned {
		t.Fatal("the new card at ply 6 was not asked")
	}
}

func TestSessionRoundTrip(t *testing.T) {
	f := newFixture(t)
	v := f.must(f.e.Start("white", -1))
	v = f.must(f.e.Move(v.Seq, "d2d4"))
	v = f.must(f.e.Advance(v.Seq))
	v = f.must(f.e.Move(v.Seq, "e2e4")) // wrong
	e2 := &Engine{Reps: f.e.Reps, Store: f.s, Now: f.e.Now}
	if got := f.must(e2.Current()); !reflect.DeepEqual(got, v) {
		t.Fatalf("after restart:\n got %+v\nwant %+v", got, v)
	}
}

func TestStaleMoveIgnored(t *testing.T) {
	f := newFixture(t)
	start := f.must(f.e.Start("white", -1))
	v := f.must(f.e.Move(start.Seq, "d2d4"))
	c1, _ := f.stored(t, f.card(0, 0))
	again := f.must(f.e.Move(start.Seq, "d2d4"))
	if !reflect.DeepEqual(again, v) {
		t.Fatalf("stale move changed the view: %+v", again)
	}
	if again := f.must(f.e.Move(start.Seq, "e2e4")); !reflect.DeepEqual(again, v) {
		t.Fatalf("stale wrong move changed the view: %+v", again)
	}
	if c2, _ := f.stored(t, f.card(0, 0)); c2.Reps != c1.Reps {
		t.Fatalf("stale move was graded: %+v", c2)
	}
	if again := f.must(f.e.Advance(v.Seq + 1)); !reflect.DeepEqual(again, v) {
		t.Fatalf("stale advance changed the view: %+v", again)
	}
}

func TestSessionLineGone(t *testing.T) {
	f := newFixture(t)
	// A session saved before the studies were rebuilt: its line is gone. Training continues in the same scope.
	if err := f.s.SaveSession([]byte(`{"Seq":7,"Side":"white","Chapter":1,"LineID":"0:a2a4","Ply":1,"Mode":"auto","Reviewed":3,"Correct":2}`)); err != nil {
		t.Fatal(err)
	}
	v := f.must(f.e.Current())
	if v.Mode != ModeLearn || v.ChapterName != "Mini B" || v.Ply != 0 || v.Reviewed != 3 || v.Correct != 2 {
		t.Fatalf("after the line vanished: %+v", v)
	}
	if again := f.must(f.e.Current()); !reflect.DeepEqual(again, v) {
		t.Fatalf("the fresh line was not saved: %+v", again)
	}

	// A side that is no longer loaded ends the session.
	if err := f.s.SaveSession([]byte(`{"Side":"black","Chapter":-1,"LineID":"0:e2e4","Mode":"auto"}`)); err != nil {
		t.Fatal(err)
	}
	if v := f.must(f.e.Current()); v.Mode != ModeDone {
		t.Fatalf("unknown side: mode %s, want done", v.Mode)
	}
	if b, _ := f.s.LoadSession(); b != nil {
		t.Fatalf("session not cleared: %s", b)
	}
}

func TestEmptyQueue(t *testing.T) {
	f := newFixture(t)
	if err := f.s.SetNewPerDay(1); err != nil {
		t.Fatal(err)
	}
	c, log := srs.Grade(srs.NewCard(f.now), true, f.now)
	c, log = srs.Grade(c, true, f.now.Add(10*time.Minute))
	if err := f.s.SaveReview(f.card(0, 0), c, log, true); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Hour)
	if v := f.must(f.e.Start("white", -1)); v.Mode != ModeDone {
		t.Fatalf("mode %s, want done", v.Mode)
	}
}

func TestChapterScope(t *testing.T) {
	f := newFixture(t)
	v := f.must(f.e.Start("white", 1))
	if v.ChapterName != "Mini B" {
		t.Fatalf("chapter 1 session started in %q", v.ChapterName)
	}
}

func TestReview(t *testing.T) {
	f := newFixture(t)
	end := f.play(t, f.must(f.e.Start("white", -1)), nil)
	v := f.must(f.e.Review(0))
	if v.Mode != ModeReview || v.ReviewPly != 0 || v.ReviewMax != 7 || v.FEN != rep.StartFEN() || v.LastMove != nil {
		t.Fatalf("review 0: %+v", v)
	}
	v = f.must(f.e.Review(1))
	if !slices.Equal(v.Comments, []string{"Own comment d4."}) || !hasShape(v, rep.Shape{Brush: "green", Orig: "c1", Dest: "f4"}) ||
		!slices.Equal(v.LastMove, []string{"d2", "d4"}) {
		t.Fatalf("review 1: %+v", v)
	}
	v = f.must(f.e.Review(3))
	if !slices.Equal(v.Comments, []string{"Bishop out."}) || v.Symbol != "!" {
		t.Fatalf("review 3: %+v", v)
	}
	if v = f.must(f.e.Review(99)); v.ReviewPly != 7 || v.Eval != "±" || v.FEN != end.FEN {
		t.Fatalf("review clamps to the end: %+v", v)
	}
	if v := f.must(f.e.NextLine(f.seq())); v.Mode == ModeReview || v.Ply != 0 {
		t.Fatalf("NextLine from review: %+v", v)
	}
}

func TestHome(t *testing.T) {
	f := newFixture(t)
	f.known(t, f.card(0, 0), -time.Hour)                                          // d4: learned, due
	f.known(t, f.card(0, 2), 24*time.Hour)                                        // Bf4: learned, not due
	f.known(t, rep.CardKey{Side: "white", Pos: "gone", Move: "a2a4"}, -time.Hour) // orphan
	cards, _ := f.s.Cards("white")
	h := Home(f.e.Reps, map[rep.Side]map[rep.CardKey]srs.Card{"white": cards}, map[rep.Side]int{"white": 2}, 10, f.now)
	if len(h.Sides) != 1 {
		t.Fatalf("sides: %+v", h.Sides)
	}
	s := h.Sides[0]
	want := []ChapterProgress{{Index: 0, Name: "Mini A", Learned: 2, Total: 5}, {Index: 1, Name: "Mini B", Learned: 1, Total: 2}}
	if s.Side != "white" || s.Due != 1 || s.NewToday != 2 || s.More != 0 || !reflect.DeepEqual(s.Chapters, want) {
		t.Fatalf("home: %+v", s)
	}

	// Nothing due and today's limit used up, with moves still to learn: offer another batch.
	f.known(t, f.card(0, 0), 24*time.Hour)
	cards, _ = f.s.Cards("white")
	h = Home(f.e.Reps, map[rep.Side]map[rep.CardKey]srs.Card{"white": cards}, map[rep.Side]int{"white": 0}, 10, f.now)
	if s := h.Sides[0]; s.Due != 0 || s.NewToday != 0 || s.More != 10 {
		t.Fatalf("home with the limit used up: %+v", s)
	}
}

func TestLearnMore(t *testing.T) {
	f := newFixture(t)
	if err := f.s.SetNewPerDay(1); err != nil {
		t.Fatal(err)
	}
	f.allKnown(t, 5*24*time.Hour, f.card(0, 6), f.card(1, 4), f.card(2, 2)) // three new cards
	end := f.play(t, f.must(f.e.Start("white", -1)), nil)                   // learns one: today's limit is used
	f.now = f.now.Add(10 * time.Minute)
	f.play(t, f.must(f.e.NextLine(end.Seq)), nil) // the recall
	done := f.must(f.e.NextLine(f.seq()))
	if done.Mode != ModeDone || done.More != 1 {
		t.Fatalf("done with new moves left should offer one more batch of 1: %+v", done)
	}
	if h, err := f.e.Home(); err != nil || h.Sides[0].More != 1 || h.Sides[0].NewToday != 0 {
		t.Fatalf("home should offer more too: %+v, %v", h, err)
	}

	if v := f.must(f.e.LearnMore(done.Seq - 1)); v.Mode != ModeDone {
		t.Fatalf("stale Learn more started training: %+v", v)
	}
	if v := f.must(f.e.LearnMore(done.Seq)); v.Mode == ModeDone {
		t.Fatalf("Learn more did not start a new line: %+v", v)
	}
	f.must(f.e.LearnMore(done.Seq)) // a double tap from the same done view
	if n, err := f.s.ExtraNewToday("white", f.now); err != nil || n != 1 {
		t.Fatalf("extra today = %d, %v; want exactly one batch of 1", n, err)
	}
	if h, _ := f.e.Home(); h.Sides[0].NewToday != 1 {
		t.Fatalf("home after Learn more: %+v", h.Sides[0])
	}

	// From the home page: the same batch, also granted only once.
	h := newFixture(t)
	if err := h.s.SetNewPerDay(1); err != nil {
		t.Fatal(err)
	}
	h.allKnown(t, 5*24*time.Hour, h.card(1, 4), h.card(2, 2))
	learned, _ := h.stored(t, h.card(0, 0))
	if err := h.s.SaveReview(h.card(0, 6), learned, fsrs.ReviewLog{Rating: fsrs.Good, Review: h.now}, true); err != nil {
		t.Fatal(err) // one card introduced today: the limit of 1 is used
	}
	for range 2 {
		if v := h.must(h.e.StartMore("white")); v.Mode == ModeDone {
			t.Fatalf("StartMore did not start a new line: %+v", v)
		}
	}
	if n, _ := h.s.ExtraNewToday("white", h.now); n != 1 {
		t.Fatalf("StartMore twice: extra = %d, want 1", n)
	}

	// Everything learned: nothing more to offer.
	g := newFixture(t)
	g.allKnown(t, 5*24*time.Hour)
	if v := g.must(g.e.Start("white", -1)); v.Mode != ModeDone || v.More != 0 {
		t.Fatalf("all learned: %+v", v)
	}
}

func TestLineCountEstimate(t *testing.T) {
	f := newFixture(t)
	r, err := rep.Load("white", repertoire.White())
	if err != nil {
		t.Fatal(err)
	}
	f.e.Reps = map[rep.Side]*rep.Repertoire{"white": r}
	v := f.must(f.e.Start("white", -1))
	v = f.must(f.e.Move(v.Seq, f.expected(t))) // 1.d4 learned: due again soon, and in every line
	// The current line covers 1.d4; at most one more line per remaining new card (10 per day, 1 used).
	if v.LineCount > 1+9 {
		t.Fatalf("LineCount = %d after the first move, want at most 10", v.LineCount)
	}
}

// A device left on an old view (same ply, earlier pass of the line) must not grade the current card.
func TestStaleViewFromEarlierPassIgnored(t *testing.T) {
	f := newFixture(t)
	stale := f.must(f.e.Start("white", -1)) // learn view at ply 0, shows the hint
	f.play(t, stale, nil)
	f.now = f.now.Add(10 * time.Minute)
	v := f.must(f.e.NextLine(f.seq())) // the recall: same line, ply 0, drill
	if v.Mode != ModeDrill || v.Ply != 0 {
		t.Fatalf("recall: %+v", v)
	}
	before, _ := f.stored(t, f.card(0, 0))
	got := f.must(f.e.Move(stale.Seq, "d2d4")) // posted from the stale learn view
	after, _ := f.stored(t, f.card(0, 0))
	if after.Reps != before.Reps || !reflect.DeepEqual(got, v) {
		t.Fatalf("stale view graded the recall: reps %d → %d, view %+v", before.Reps, after.Reps, got)
	}
}

// Every step re-renders; with the whole Black repertoire due (coming back after a break) it must stay quick.
func TestRenderFastWithManyDue(t *testing.T) {
	f := newFixture(t)
	r, err := rep.Load("black", repertoire.Black())
	if err != nil {
		t.Fatal(err)
	}
	f.e.Reps = map[rep.Side]*rep.Repertoire{"black": r}
	for k := range r.CardLines {
		c := srs.Card{Due: f.now.Add(-time.Hour), Stability: 5, Difficulty: 5, ScheduledDays: 5, Reps: 3,
			State: fsrs.Review, LastReview: f.now.Add(-120 * time.Hour)}
		if err := f.s.SaveReview(k, c, fsrs.ReviewLog{Rating: fsrs.Good, Review: c.LastReview}, false); err != nil {
			t.Fatal(err)
		}
	}
	f.must(f.e.Start("black", -1))
	start := time.Now()
	for range 5 {
		f.must(f.e.Current())
	}
	if per := time.Since(start) / 5; per > 60*time.Millisecond {
		t.Fatalf("Current() takes %v with every card due, want under 60ms", per)
	}
}
