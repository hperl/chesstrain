package repertoire

import (
	"bytes"
	"testing"

	"github.com/hperl/chesstrain/internal/freq"
	"github.com/hperl/chesstrain/internal/rep"
)

func TestEmbeddedRepertoires(t *testing.T) {
	for name, data := range map[string][]byte{"white": White(), "black": Black()} {
		if len(data) == 0 {
			t.Fatalf("%s: embedded repertoire is empty", name)
		}
		if !bytes.HasPrefix(data, []byte(`[Event "`)) {
			t.Fatalf("%s: embedded repertoire does not start with an Event header", name)
		}
	}
}

// The frequency files must parse and cover the studies. Small study edits may leave a few positions without Lichess
// figures until the next `go generate ./...` with LICHESS_TOKEN set; the trainer copes with that.
func TestEmbeddedFrequencies(t *testing.T) {
	for _, c := range []struct {
		side      rep.Side
		pgn, freq []byte
	}{{"white", White(), WhiteFrequency()}, {"black", Black(), BlackFrequency()}} {
		r, err := rep.Load(c.side, c.pgn)
		if err != nil {
			t.Fatal(err)
		}
		tb, err := freq.Load(c.freq)
		if err != nil {
			t.Fatalf("%s: %v", c.side, err)
		}
		wanted := freq.Wanted(r)
		covered := 0
		for key := range wanted {
			if p, ok := tb.Positions[key]; ok && p.DB != nil {
				covered++
			}
		}
		if covered < len(wanted)*9/10 {
			t.Errorf("%s: only %d of %d positions have Lichess figures; run go generate ./... with LICHESS_TOKEN set",
				c.side, covered, len(wanted))
		}
	}
}
