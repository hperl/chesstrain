// Package repertoire embeds the two annotated repertoire studies. The PGN files in this folder are the canonical
// copies; the study pipeline in ~/Chess writes them through symlinks.
package repertoire

import _ "embed"

//go:embed white.pgn
var white []byte

//go:embed black.pgn
var black []byte

// White returns the White repertoire (Jobava London) as PGN.
func White() []byte { return white }

// Black returns the Black repertoire (Accelerated Dragon, Grünfeld and the other 1.d4 lines) as PGN.
func Black() []byte { return black }
