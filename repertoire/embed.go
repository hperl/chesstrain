// Package repertoire embeds the two annotated repertoire studies. The PGN files in this folder are the canonical
// copies; the study pipeline in ~/Chess writes them through symlinks.
package repertoire

// The frequency files say how often opponents play each repertoire move (see tools/freqgen). Regenerate them after
// editing a study; set LICHESS_TOKEN to look up new positions and CHESSTRAIN_GAMES to recount your own games.
//go:generate go run ../tools/freqgen -side white -pgn white.pgn -out frequency_white.json -games=$CHESSTRAIN_GAMES
//go:generate go run ../tools/freqgen -side black -pgn black.pgn -out frequency_black.json -games=$CHESSTRAIN_GAMES

import _ "embed"

//go:embed white.pgn
var white []byte

//go:embed black.pgn
var black []byte

// White returns the White repertoire (Jobava London) as PGN.
func White() []byte { return white }

// Black returns the Black repertoire (Accelerated Dragon, Grünfeld and the other 1.d4 lines) as PGN.
func Black() []byte { return black }

//go:embed frequency_white.json
var whiteFrequency []byte

//go:embed frequency_black.json
var blackFrequency []byte

// WhiteFrequency returns how often opponents play each move of the White repertoire, as JSON for freq.Load.
func WhiteFrequency() []byte { return whiteFrequency }

// BlackFrequency returns how often opponents play each move of the Black repertoire, as JSON for freq.Load.
func BlackFrequency() []byte { return blackFrequency }
