package rep

import (
	"slices"
	"strings"

	"github.com/corentings/chess/v2"
)

// PositionKey returns the first four FEN fields. With legalEP the en-passant square is kept only if an en-passant
// capture is actually legal, as python-chess does, so the same position reached by different move orders has one key.
func PositionKey(fen string, legalEP bool) string {
	f := strings.Fields(fen)
	if len(f) < 4 {
		return fen
	}
	f = f[:4]
	if legalEP && f[3] != "-" {
		pos := position(fen)
		legal := false
		if pos != nil {
			for _, m := range pos.ValidMoves() {
				if m.HasTag(chess.EnPassant) {
					legal = true
					break
				}
			}
		}
		if !legal {
			f[3] = "-"
		}
	}
	return strings.Join(f, " ")
}

// StartFEN is the FEN of the initial position.
func StartFEN() string { return chess.StartingPosition().String() }

// LegalDests maps each from-square to its legal to-squares, sorted, as chessground expects.
func LegalDests(fen string) map[string][]string {
	pos := position(fen)
	if pos == nil {
		return nil
	}
	out := map[string][]string{}
	for _, m := range pos.ValidMoves() {
		from := m.S1().String()
		out[from] = append(out[from], m.S2().String())
	}
	for k := range out {
		slices.Sort(out[k])
		out[k] = slices.Compact(out[k])
	}
	return out
}

func position(fen string) *chess.Position {
	pos := &chess.Position{}
	if err := pos.UnmarshalText([]byte(fen)); err != nil {
		return nil
	}
	return pos
}
