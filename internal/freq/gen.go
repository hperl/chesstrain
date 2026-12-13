package freq

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/corentings/chess/v2"

	"github.com/hperl/chesstrain/internal/pgn"
	"github.com/hperl/chesstrain/internal/rep"
)

// maxPly bounds how deep CountOwn follows a game; the repertoire ends well before.
const maxPly = 40

// Wanted returns the position keys where the repertoire expects an opponent move.
func Wanted(r *rep.Repertoire) map[string]bool {
	w := map[string]bool{}
	for _, l := range r.Lines {
		for _, n := range l.Nodes {
			if !n.Own {
				w[n.KeyBefore] = true
			}
		}
	}
	return w
}

// CountOwn adds the opponent's moves in wanted positions from one PGN file of the user's games to into, and returns
// how many games it counted. The user is the player named in most of the file's games; only games where they play
// side count. Daily and correspondence games, variants and games from a set-up position are skipped.
func CountOwn(data []byte, side rep.Side, wanted map[string]bool, into map[string]*Counts) (int, error) {
	games, err := pgn.Parse(data)
	if err != nil {
		return 0, err
	}
	names := map[string]int{}
	for _, g := range games {
		names[strings.ToLower(g.Headers["White"])]++
		names[strings.ToLower(g.Headers["Black"])]++
	}
	me, most := "", 0
	for name, n := range names {
		if n > most || n == most && name < me {
			me, most = name, n
		}
	}
	tag, own := "White", chess.White
	if side == "black" {
		tag, own = "Black", chess.Black
	}
	counted := 0
	for _, g := range games {
		h := g.Headers
		if strings.ToLower(h[tag]) != me || !live(h["TimeControl"]) ||
			(h["Variant"] != "" && h["Variant"] != "Standard") || h["FEN"] != "" || h["SetUp"] == "1" {
			continue
		}
		counted++
		pos := chess.StartingPosition()
		moves := g.Moves
		for ply := 1; ply <= maxPly && len(moves) > 0; ply++ {
			m, err := chess.AlgebraicNotation{}.Decode(pos, moves[0].SAN)
			if err != nil {
				break // a broken game: keep what was counted so far
			}
			if pos.Turn() != own {
				if key := rep.PositionKey(pos.String(), true); wanted[key] {
					c := into[key]
					if c == nil {
						c = &Counts{Moves: map[string]int{}}
						into[key] = c
					}
					c.Total++
					c.Moves[chess.UCINotation{}.Encode(pos, m)]++
				}
			}
			pos = pos.Update(m)
			moves = moves[0].Children
		}
	}
	return counted, nil
}

// liveTC matches the time control of a live game ("300+3", "600"); daily and correspondence games look different
// ("1/86400", "-", "2 days per move").
var liveTC = regexp.MustCompile(`^\d+(\+\d+)?$`)

func live(tc string) bool { return tc == "" || liveTC.MatchString(tc) }

// Explorer asks the Lichess opening explorer how often each move was played from a position.
type Explorer struct {
	BaseURL string // https://explorer.lichess.ovh
	Token   string // a Lichess API token; the explorer refuses anonymous requests
	Source  Source
	Client  *http.Client  // http.DefaultClient if nil
	Wait    time.Duration // pause after a 429 before retrying; a minute if zero, as Lichess asks
}

// Fetch returns the explorer's counts for a position key.
func (e *Explorer) Fetch(ctx context.Context, key string) (Counts, error) {
	q := url.Values{
		"variant":     {"standard"},
		"fen":         {key + " 0 1"},
		"speeds":      {e.Source.Speeds},
		"ratings":     {e.Source.Ratings},
		"moves":       {"30"},
		"topGames":    {"0"},
		"recentGames": {"0"},
	}
	client, wait := e.Client, e.Wait
	if client == nil {
		client = http.DefaultClient
	}
	if wait == 0 {
		wait = time.Minute
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.BaseURL+"/lichess?"+q.Encode(), nil)
		if err != nil {
			return Counts{}, err
		}
		req.Header.Set("Authorization", "Bearer "+e.Token)
		resp, err := client.Do(req)
		if err != nil {
			return Counts{}, err
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 5 {
			resp.Body.Close()
			select {
			case <-time.After(wait):
				continue
			case <-ctx.Done():
				return Counts{}, ctx.Err()
			}
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return Counts{}, fmt.Errorf("explorer: %s for %q", resp.Status, key)
		}
		var body struct {
			White, Draws, Black int
			Moves               []struct {
				UCI                 string
				White, Draws, Black int
			}
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			return Counts{}, fmt.Errorf("explorer: %w", err)
		}
		c := Counts{Total: body.White + body.Draws + body.Black, Moves: map[string]int{}}
		for _, m := range body.Moves {
			c.Moves[m.UCI] = m.White + m.Draws + m.Black
		}
		if len(c.Moves) == 0 {
			c.Moves = nil
		}
		return c, nil
	}
}

// Sync fits the table to the repertoire's positions: positions no longer wanted are dropped, Lichess figures from
// another source are discarded, and own counts, when given, replace the old ones.
func (t *Table) Sync(wanted map[string]bool, src Source, own map[string]*Counts) {
	if t.Positions == nil {
		t.Positions = map[string]Position{}
	}
	resetDB := t.Source != src
	t.Source = src
	for key := range t.Positions {
		if !wanted[key] {
			delete(t.Positions, key)
		}
	}
	for key := range wanted {
		p := t.Positions[key]
		if resetDB {
			p.DB = nil
		}
		if own != nil {
			p.Own = own[key]
		}
		t.Positions[key] = p
	}
}

// Missing returns the positions without Lichess figures yet, sorted.
func (t Table) Missing() []string {
	var keys []string
	for key, p := range t.Positions {
		if p.DB == nil {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}
