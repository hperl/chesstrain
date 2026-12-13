// Package store keeps the trainer's progress in SQLite: one row per card, a review log, settings and the saved
// training session. The repertoire itself is never stored; cards are matched to it by (side, position, move).
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/open-spaced-repetition/go-fsrs/v4"
	_ "modernc.org/sqlite"

	"github.com/hperl/chesstrain/internal/rep"
	"github.com/hperl/chesstrain/internal/srs"
)

const schema = `
CREATE TABLE IF NOT EXISTS cards (
	side TEXT NOT NULL, pos TEXT NOT NULL, move TEXT NOT NULL,
	due INTEGER NOT NULL, stability REAL NOT NULL, difficulty REAL NOT NULL, scheduled_days INTEGER NOT NULL,
	reps INTEGER NOT NULL, lapses INTEGER NOT NULL, state INTEGER NOT NULL, last_review INTEGER NOT NULL,
	remaining_steps INTEGER NOT NULL, introduced_at INTEGER NOT NULL,
	PRIMARY KEY (side, pos, move)
);
CREATE INDEX IF NOT EXISTS cards_introduced ON cards (side, introduced_at);
CREATE TABLE IF NOT EXISTS reviews (
	id INTEGER PRIMARY KEY, side TEXT NOT NULL, pos TEXT NOT NULL, move TEXT NOT NULL,
	at INTEGER NOT NULL, rating INTEGER NOT NULL, state INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS session (id INTEGER PRIMARY KEY CHECK (id = 1), data BLOB NOT NULL);
`

const defaultNewPerDay = 10

// Store is the trainer database.
type Store struct{ db *sql.DB }

// Open opens (or creates) the database at path, creating its folder and the schema.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}

// Cards returns every stored card of side, including cards whose move is no longer in the repertoire.
func (s *Store) Cards(side rep.Side) (map[rep.CardKey]srs.Card, error) {
	rows, err := s.db.Query(`SELECT pos, move, due, stability, difficulty, scheduled_days, reps, lapses, state,
		last_review, remaining_steps FROM cards WHERE side = ?`, string(side))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[rep.CardKey]srs.Card{}
	for rows.Next() {
		var k rep.CardKey
		var c srs.Card
		var due, last int64
		if err := rows.Scan(&k.Pos, &k.Move, &due, &c.Stability, &c.Difficulty, &c.ScheduledDays, &c.Reps,
			&c.Lapses, &c.State, &last, &c.RemainingSteps); err != nil {
			return nil, err
		}
		k.Side = side
		c.Due, c.LastReview = fromUnix(due), fromUnix(last)
		out[k] = c
	}
	return out, rows.Err()
}

// SaveReview stores the card's new state and logs the review, in one transaction. introduced marks the first
// presentation of a new card; it counts toward the daily limit for new cards.
func (s *Store) SaveReview(k rep.CardKey, c srs.Card, log fsrs.ReviewLog, introduced bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var introducedAt int64
	if introduced {
		introducedAt = unix(log.Review)
		if introducedAt == 0 {
			introducedAt = time.Now().Unix()
		}
	}
	if _, err := tx.Exec(`INSERT INTO cards (side, pos, move, due, stability, difficulty, scheduled_days, reps,
		lapses, state, last_review, remaining_steps, introduced_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (side, pos, move) DO UPDATE SET due = excluded.due, stability = excluded.stability,
		difficulty = excluded.difficulty, scheduled_days = excluded.scheduled_days, reps = excluded.reps,
		lapses = excluded.lapses, state = excluded.state, last_review = excluded.last_review,
		remaining_steps = excluded.remaining_steps,
		introduced_at = CASE WHEN cards.introduced_at = 0 THEN excluded.introduced_at ELSE cards.introduced_at END`,
		string(k.Side), k.Pos, k.Move, unix(c.Due), c.Stability, c.Difficulty, c.ScheduledDays, c.Reps, c.Lapses,
		int(c.State), unix(c.LastReview), c.RemainingSteps, introducedAt); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO reviews (side, pos, move, at, rating, state) VALUES (?,?,?,?,?,?)`,
		string(k.Side), k.Pos, k.Move, unix(log.Review), int(log.Rating), int(log.State)); err != nil {
		return err
	}
	return tx.Commit()
}

// IntroducedToday counts the side's cards first shown since local midnight of now (in now's location).
func (s *Store) IntroducedToday(side rep.Side, now time.Time) (int, error) {
	y, m, d := now.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM cards WHERE side = ? AND introduced_at >= ?`,
		string(side), start.Unix()).Scan(&n)
	return n, err
}

// NewPerDay is how many new cards may be introduced per side and day.
func (s *Store) NewPerDay() (int, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'new_per_day'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultNewPerDay, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 100 {
		return defaultNewPerDay, nil
	}
	return n, nil
}

// SetNewPerDay sets the daily limit for new cards, 1 to 100.
func (s *Store) SetNewPerDay(n int) error {
	if n < 1 || n > 100 {
		return fmt.Errorf("new cards per day must be between 1 and 100, got %d", n)
	}
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES ('new_per_day', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, strconv.Itoa(n))
	return err
}

// ExtraNewToday is how many new cards beyond the daily limit the user asked for today (local date of now).
func (s *Store) ExtraNewToday(side rep.Side, now time.Time) (int, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, "extra_new_"+string(side)).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	day, count, ok := strings.Cut(v, " ")
	n, convErr := strconv.Atoi(count)
	if !ok || convErr != nil || day != now.Format(time.DateOnly) {
		return 0, nil
	}
	return n, nil
}

// AddExtraNew raises today's new-card limit for side by n; it lapses at local midnight.
func (s *Store) AddExtraNew(side rep.Side, now time.Time, n int) error {
	cur, err := s.ExtraNewToday(side, now)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		"extra_new_"+string(side), now.Format(time.DateOnly)+" "+strconv.Itoa(cur+n))
	return err
}

// SaveSession stores the serialized training session.
func (s *Store) SaveSession(b []byte) error {
	_, err := s.db.Exec(`INSERT INTO session (id, data) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET data = excluded.data`, b)
	return err
}

// LoadSession returns the saved session, or nil if there is none.
func (s *Store) LoadSession() ([]byte, error) {
	var b []byte
	err := s.db.QueryRow(`SELECT data FROM session WHERE id = 1`).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return b, err
}

// ClearSession removes the saved session.
func (s *Store) ClearSession() error {
	_, err := s.db.Exec(`DELETE FROM session WHERE id = 1`)
	return err
}
