package freq

import (
	"math"
	"testing"
)

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func TestProb(t *testing.T) {
	tb := Table{Positions: map[string]Position{
		"db only":  {DB: &Counts{Total: 200, Moves: map[string]int{"e7e5": 50}}},
		"blend":    {DB: &Counts{Total: 1000, Moves: map[string]int{"e7e5": 500}}, Own: &Counts{Total: 100, Moves: map[string]int{"e7e5": 30}}},
		"own only": {DB: &Counts{Total: 0}, Own: &Counts{Total: 10, Moves: map[string]int{"e7e5": 4}}},
		"empty":    {DB: &Counts{Total: 0}},
	}}

	p, ok := tb.Prob("db only", "e7e5")
	near(t, "db only", p, 0.25)
	if !ok {
		t.Error("db only: no data")
	}
	// Own games count fully once there are many of them: (30 + 20·0.5) / (100 + 20).
	p, _ = tb.Prob("blend", "e7e5")
	near(t, "blend", p, 40.0/120)
	p, _ = tb.Prob("own only", "e7e5")
	near(t, "own only", p, 0.4)
	p, ok = tb.Prob("db only", "d7d5")
	near(t, "unplayed move", p, 0)
	if !ok {
		t.Error("unplayed move: no data")
	}
	for _, key := range []string{"empty", "missing"} {
		if _, ok := tb.Prob(key, "e7e5"); ok {
			t.Errorf("%s: want no data", key)
		}
	}
}

func TestLoadRoundTrip(t *testing.T) {
	in := Table{Source: Source{Ratings: "1400,1600", Speeds: "blitz,rapid"}, Positions: map[string]Position{
		"k": {DB: &Counts{Total: 3, Moves: map[string]int{"a2a3": 3}}},
	}}
	data, err := in.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := out.Prob("k", "a2a3"); p != 1 || out.Source != in.Source {
		t.Fatalf("round trip lost data: %+v", out)
	}
	if empty, err := Load(nil); err != nil || len(empty.Positions) != 0 {
		t.Fatalf("Load(nil) = %+v, %v; want an empty table", empty, err)
	}
}
