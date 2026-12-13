// Package freq holds how often opponents play each move in the repertoire's positions: counts from the Lichess
// opening explorer at the user's rating, and counts from the user's own games. The trainer uses them to teach the
// most likely lines first.
package freq

import (
	"encoding/json"
)

// OwnWeight is how many of the user's own games weigh as much as the Lichess figures. With fewer games in a
// position the Lichess share dominates; with many, the user's opponents do.
const OwnWeight = 20

// Counts is how many games reached a position and how many of them continued with each move (UCI).
type Counts struct {
	Total int            `json:"total"`
	Moves map[string]int `json:"moves,omitempty"`
}

// Position holds both sources for one position (a rep.PositionKey with the opponent to move). DB is nil until the
// explorer was asked.
type Position struct {
	DB  *Counts `json:"db,omitempty"`
	Own *Counts `json:"own,omitempty"`
}

// Source records which explorer games DB counts come from.
type Source struct {
	Ratings string `json:"ratings"`
	Speeds  string `json:"speeds"`
}

// Table is the frequency data of one repertoire.
type Table struct {
	Source    Source              `json:"source"`
	Positions map[string]Position `json:"positions"`
}

// Load reads a table written by Marshal. Empty data gives an empty table.
func Load(data []byte) (Table, error) {
	t := Table{Positions: map[string]Position{}}
	if len(data) == 0 {
		return t, nil
	}
	if err := json.Unmarshal(data, &t); err != nil {
		return Table{}, err
	}
	if t.Positions == nil {
		t.Positions = map[string]Position{}
	}
	return t, nil
}

// Marshal writes the table as indented JSON with sorted keys, so regenerating it gives small diffs.
func (t Table) Marshal() ([]byte, error) {
	b, err := json.MarshalIndent(t, "", " ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Prob returns the share of games in which the opponent plays uci from the position key. The user's own games are
// blended with the Lichess share as a prior worth OwnWeight games. ok is false when neither source has a game there.
func (t Table) Prob(key, uci string) (p float64, ok bool) {
	pos := t.Positions[key]
	var own, ownMove float64
	if pos.Own != nil {
		own, ownMove = float64(pos.Own.Total), float64(pos.Own.Moves[uci])
	}
	if pos.DB == nil || pos.DB.Total == 0 {
		if own == 0 {
			return 0, false
		}
		return ownMove / own, true
	}
	prior := float64(pos.DB.Moves[uci]) / float64(pos.DB.Total)
	return (ownMove + OwnWeight*prior) / (own + OwnWeight), true
}
