// Package train runs a training session: which line comes next, what the board waits for at each move, how answers
// are graded, and which annotations may be shown.
package train

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
)

// CardStore is the part of the store the engine needs.
type CardStore interface {
	Cards(rep.Side) (map[rep.CardKey]srs.Card, error)
	SaveReview(rep.CardKey, srs.Card, fsrs.ReviewLog, bool) error
	IntroducedToday(rep.Side, time.Time) (int, error)
	NewPerDay() (int, error)
	ExtraNewToday(rep.Side, time.Time) (int, error)
	AddExtraNew(rep.Side, time.Time, int) error
	SaveSession([]byte) error
	LoadSession() ([]byte, error)
	ClearSession() error
}

// Session is the persisted state of the training in progress. It is saved after every change, so a reload or a
// second device continues where the last one stopped.
type Session struct {
	Seq       int // incremented on every change; a request made from an older view is stale
	Side      rep.Side
	Chapter   int // -1 = the whole side
	LineID    string
	Ply       int // moves already on the board
	Mode      Mode
	ReviewPly int
	LinesDone int
	LinesLeft int    // estimated when the line starts; recomputing it on every step is too slow
	Flash     string // symbol of the move just drilled, shown once
	Message   string

	Reviewed, Correct, Learned int
}

// WrongMove is the message shown after a move that isn't in the repertoire.
const WrongMove = "Not your repertoire move."

// Engine is the trainer. Its methods are safe for concurrent use; they run one at a time.
type Engine struct {
	Reps  map[rep.Side]*rep.Repertoire
	Store CardStore
	Now   func() time.Time

	mu sync.Mutex
}

// Start begins a new session for side, for one chapter or the whole side (chapter -1).
func (e *Engine) Start(side rep.Side, chapter int) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.Reps[side]
	if r == nil {
		return View{}, fmt.Errorf("unknown side %q", side)
	}
	if chapter < -1 || chapter >= len(r.Chapters) {
		return View{}, fmt.Errorf("unknown chapter %d", chapter)
	}
	s := &Session{Side: side, Chapter: chapter}
	if err := e.nextLine(s); err != nil {
		return View{}, err
	}
	return e.persist(s)
}

// LearnMore raises today's new-card limit by one more batch (the daily limit) and goes on training, from the done
// view with this seq. Stale requests, including a second tap on the same done view, return the current view.
func (e *Engine) LearnMore(seq int) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.load()
	if err != nil || s == nil || s.Seq != seq || s.Mode != ModeDone || e.Reps[s.Side] == nil {
		return e.renderOr(s, err)
	}
	if err := e.grantMore(s.Side); err != nil {
		return View{}, err
	}
	if err := e.nextLine(s); err != nil {
		return View{}, err
	}
	return e.persist(s)
}

// StartMore is LearnMore from the start page: it grants the batch unless today's limit still has room (so a repeated
// request adds nothing) and starts a session for the whole side.
func (e *Engine) StartMore(side rep.Side) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Reps[side] == nil {
		return View{}, fmt.Errorf("unknown side %q", side)
	}
	if err := e.grantMore(side); err != nil {
		return View{}, err
	}
	s := &Session{Side: side, Chapter: -1}
	if err := e.nextLine(s); err != nil {
		return View{}, err
	}
	return e.persist(s)
}

// grantMore gives today a fresh batch of new cards, the size of the daily limit, if the limit is used up.
func (e *Engine) grantMore(side rep.Side) error {
	now := e.Now()
	left, err := e.newLeft(side, now)
	if err != nil || left > 0 {
		return err
	}
	perDay, err := e.Store.NewPerDay()
	if err != nil {
		return err
	}
	return e.Store.AddExtraNew(side, now, perDay-left) // left ≤ 0: a finished line may have overshot the limit
}

// Home computes the start page from the store.
func (e *Engine) Home() (HomeView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.Now()
	perDay, err := e.Store.NewPerDay()
	if err != nil {
		return HomeView{}, err
	}
	cards := map[rep.Side]map[rep.CardKey]srs.Card{}
	newLeft := map[rep.Side]int{}
	for side := range e.Reps {
		if cards[side], err = e.Store.Cards(side); err != nil {
			return HomeView{}, err
		}
		if newLeft[side], err = e.newLeft(side, now); err != nil {
			return HomeView{}, err
		}
	}
	return Home(e.Reps, cards, newLeft, perDay, now), nil
}

// Current returns the saved session's view, or a done view if there is none.
func (e *Engine) Current() (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.load()
	if err != nil {
		return View{}, err
	}
	return e.render(s)
}

// Advance plays the pending automatic move. seq is the Seq of the view the request comes from; a request from any
// other view (a double tap, a second device, an old tab) is stale and returns the current view unchanged.
func (e *Engine) Advance(seq int) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.load()
	if err != nil || s == nil || s.Seq != seq || s.Mode != ModeAuto {
		return e.renderOr(s, err)
	}
	_, line := e.line(s)
	if line == nil {
		return e.render(s)
	}
	s.Ply++
	s.Flash, s.Message = "", ""
	if s.Mode, err = e.modeAt(s.Side, line, s.Ply); err != nil {
		return View{}, err
	}
	return e.persist(s)
}

// Move answers the current question with a UCI move, made from the view with this seq. Stale requests return the
// current view unchanged.
func (e *Engine) Move(seq int, uci string) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.load()
	if err != nil || s == nil || s.Seq != seq || (s.Mode != ModeLearn && s.Mode != ModeDrill && s.Mode != ModeWrong) {
		return e.renderOr(s, err)
	}
	_, line := e.line(s)
	if line == nil || s.Ply >= len(line.Nodes) {
		return e.render(s)
	}
	n := line.Nodes[s.Ply]
	k := n.Card(s.Side)
	if uci == n.UCI || (len(n.UCI) == 5 && uci == n.UCI[:4]) {
		switch s.Mode {
		case ModeLearn:
			err = e.grade(k, true, true)
			s.Learned++
		case ModeDrill:
			err = e.grade(k, true, false)
			s.Reviewed++
			s.Correct++
			s.Flash = symbol(n)
		}
		if err != nil {
			return View{}, err
		}
		s.Ply++
		s.Message = ""
		if s.Mode, err = e.modeAt(s.Side, line, s.Ply); err != nil {
			return View{}, err
		}
		return e.persist(s)
	}
	switch s.Mode {
	case ModeLearn:
		err = e.grade(k, false, true)
		s.Learned++
	case ModeDrill:
		err = e.grade(k, false, false)
		s.Reviewed++
	}
	if err != nil {
		return View{}, err
	}
	s.Mode, s.Message = ModeWrong, WrongMove
	return e.persist(s)
}

// NextLine leaves the finished line and starts the next one (or ends the session). Stale requests are ignored.
func (e *Engine) NextLine(seq int) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.load()
	if err != nil || s == nil || s.Seq != seq || (s.Mode != ModeLineEnd && s.Mode != ModeReview) {
		return e.renderOr(s, err)
	}
	s.LinesDone++
	if err := e.nextLine(s); err != nil {
		return View{}, err
	}
	return e.persist(s)
}

// Review shows the finished line at ply (clamped to 0..length) with all annotations.
func (e *Engine) Review(ply int) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.load()
	if err != nil || s == nil || (s.Mode != ModeLineEnd && s.Mode != ModeReview) {
		return e.renderOr(s, err)
	}
	_, line := e.line(s)
	if line == nil {
		return e.render(s)
	}
	s.Mode, s.ReviewPly = ModeReview, max(0, min(ply, len(line.Nodes)))
	return e.persist(s)
}

func (e *Engine) load() (*Session, error) {
	b, err := e.Store.LoadSession()
	if err != nil || b == nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		// An unreadable session (e.g. from an older version) is dropped, not fatal.
		return nil, e.Store.ClearSession()
	}
	if s.Mode == ModeDone {
		return &s, nil
	}
	r, line := e.line(&s)
	if r == nil {
		return nil, e.Store.ClearSession()
	}
	if line == nil || s.Ply > len(line.Nodes) {
		// The studies were rebuilt and the line is gone: go on with the next line in the same scope.
		if s.Chapter >= len(r.Chapters) {
			s.Chapter = -1
		}
		if err := e.nextLine(&s); err != nil {
			return nil, err
		}
		if err := e.save(&s); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

func (e *Engine) save(s *Session) error {
	s.Seq++
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return e.Store.SaveSession(b)
}

func (e *Engine) persist(s *Session) (View, error) {
	if err := e.save(s); err != nil {
		return View{}, err
	}
	return e.render(s)
}

// line finds the session's line. It is nil when the repertoire changed and the line no longer exists.
func (e *Engine) line(s *Session) (*rep.Repertoire, *rep.Line) {
	r := e.Reps[s.Side]
	if r == nil {
		return nil, nil
	}
	return r, findLine(r, s.LineID)
}

func (e *Engine) newLeft(side rep.Side, now time.Time) (int, error) {
	introduced, err := e.Store.IntroducedToday(side, now)
	if err != nil {
		return 0, err
	}
	perDay, err := e.Store.NewPerDay()
	if err != nil {
		return 0, err
	}
	extra, err := e.Store.ExtraNewToday(side, now)
	if err != nil {
		return 0, err
	}
	return perDay + extra - introduced, nil
}

// nextLine moves s to the next line in the queue, or to done.
func (e *Engine) nextLine(s *Session) error {
	r := e.Reps[s.Side]
	now := e.Now()
	cards, err := e.Store.Cards(s.Side)
	if err != nil {
		return err
	}
	newLeft, err := e.newLeft(s.Side, now)
	if err != nil {
		return err
	}
	s.Ply, s.ReviewPly, s.Flash, s.Message = 0, 0, "", ""
	i := pick(r, s.Chapter, cards, newLeft, now)
	if i < 0 {
		s.LineID, s.Mode = "", ModeDone
		return nil
	}
	s.LineID = r.Lines[i].ID
	s.LinesLeft = linesLeft(r, s.Chapter, s.LineID, cards, newLeft, now)
	s.Mode, err = e.modeAt(s.Side, &r.Lines[i], 0)
	return err
}

// modeAt decides what the board waits for with ply moves played.
func (e *Engine) modeAt(side rep.Side, l *rep.Line, ply int) (Mode, error) {
	if ply >= len(l.Nodes) {
		return ModeLineEnd, nil
	}
	n := l.Nodes[ply]
	if !n.Own {
		return ModeAuto, nil
	}
	cards, err := e.Store.Cards(side)
	if err != nil {
		return "", err
	}
	c, ok := cards[n.Card(side)]
	switch {
	case !ok:
		return ModeLearn, nil
	case srs.IsDue(c, e.Now()):
		return ModeDrill, nil
	default:
		return ModeAuto, nil
	}
}

func (e *Engine) grade(k rep.CardKey, correct, introduced bool) error {
	now := e.Now()
	cards, err := e.Store.Cards(k.Side)
	if err != nil {
		return err
	}
	c, ok := cards[k]
	if !ok {
		c = srs.NewCard(now)
	}
	c, log := srs.Grade(c, correct, now)
	return e.Store.SaveReview(k, c, log, introduced)
}

func (e *Engine) renderOr(s *Session, err error) (View, error) {
	if err != nil {
		return View{}, err
	}
	return e.render(s)
}

// more is how many new cards LearnMore would add for a finished session: the daily limit, or 0 if every card in
// the session's scope is already known.
func (e *Engine) more(s *Session) (int, error) {
	r := e.Reps[s.Side]
	if r == nil {
		return 0, nil
	}
	cards, err := e.Store.Cards(s.Side)
	if err != nil {
		return 0, err
	}
	for k, lines := range r.CardLines {
		if _, seen := cards[k]; seen {
			continue
		}
		for _, i := range lines {
			if inScope(s.Chapter, &r.Lines[i]) {
				return e.Store.NewPerDay()
			}
		}
	}
	return 0, nil
}

func summary(s *Session, v View) View {
	v.Reviewed, v.Correct, v.Learned = s.Reviewed, s.Correct, s.Learned
	return v
}

// render builds the view for s. Annotations are added only where AnnotationsVisible allows them.
func (e *Engine) render(s *Session) (View, error) {
	if s == nil {
		return View{Mode: ModeDone}, nil
	}
	if s.Mode == ModeDone {
		v := summary(s, View{Seq: s.Seq, Side: string(s.Side), Orientation: string(s.Side), Mode: ModeDone})
		more, err := e.more(s)
		v.More = more
		return v, err
	}
	r, line := e.line(s)
	if line == nil || s.Ply > len(line.Nodes) {
		return View{Mode: ModeDone}, e.Store.ClearSession()
	}
	nodes := line.Nodes
	v := summary(s, View{
		Seq:         s.Seq,
		Side:        string(s.Side),
		ChapterName: r.Chapters[line.Chapter].Name,
		LineNo:      s.LinesDone + 1,
		Orientation: string(s.Side),
		Ply:         s.Ply,
		Mode:        s.Mode,
		Message:     s.Message,
	})
	v.LineCount = v.LineNo + s.LinesLeft
	at := func(ply int) {
		v.FEN, v.LastMove = rep.StartFEN(), nil
		if ply > 0 {
			v.FEN, v.LastMove = nodes[ply-1].FEN, squares(nodes[ply-1].UCI)
		}
	}
	at(s.Ply)

	switch s.Mode {
	case ModeLearn, ModeWrong:
		n := nodes[s.Ply]
		v.Dests = rep.LegalDests(v.FEN)
		hint := squares(n.UCI)
		v.Shapes = withShapes([]rep.Shape{{Brush: "paleBlue", Orig: hint[0], Dest: hint[1]}}, n.Shapes)
		if s.Ply > 0 && !nodes[s.Ply-1].Own {
			v.Comments = appendComment(v.Comments, nodes[s.Ply-1].Comment)
		}
		v.Comments = appendComment(v.Comments, n.Comment)
		v.Symbol = symbol(n)
	case ModeDrill:
		v.Dests = rep.LegalDests(v.FEN)
	case ModeAuto:
		v.AutoAdvance = true
		v.Symbol = s.Flash
	case ModeLineEnd:
		leaf := nodes[len(nodes)-1]
		for i := len(nodes) - 1; i >= 0; i-- {
			if nodes[i].Own {
				v.Shapes = withShapes(nil, nodes[i].Shapes)
				break
			}
		}
		v.Comments, v.Note = leafText(leaf)
		v.Symbol, v.Eval = symbol(leaf), eval(leaf)
	case ModeReview:
		v.ReviewPly, v.ReviewMax = s.ReviewPly, len(nodes)
		at(s.ReviewPly)
		if s.ReviewPly > 0 {
			n := nodes[s.ReviewPly-1]
			v.Shapes = withShapes(nil, n.Shapes)
			if s.ReviewPly == len(nodes) {
				v.Comments, v.Note = leafText(n)
			} else {
				v.Comments = appendComment(nil, n.Comment)
			}
			v.Symbol, v.Eval = symbol(n), eval(n)
		}
	}
	return v, nil
}

func leafText(leaf *rep.Node) ([]string, string) {
	if isNote(leaf.Comment) {
		return nil, leaf.Comment
	}
	return appendComment(nil, leaf.Comment), ""
}
