// Package fixture loads the python-chess parity fixtures written by tools/pgn_fixture.py. Regenerate them after
// changing a repertoire with `go generate ./...` (needs uv).
package fixture

//go:generate uv run -q --with chess python ../../tools/pgn_fixture.py white ../../repertoire/white.pgn testdata/white.json
//go:generate uv run -q --with chess python ../../tools/pgn_fixture.py black ../../repertoire/black.pgn testdata/black.json

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Node is one move as python-chess sees it.
type Node struct {
	Path      string   `json:"path"`
	UCI       string   `json:"uci"`
	Key       string   `json:"key"`
	KeyBefore string   `json:"key_before"`
	NAGs      []int    `json:"nags"`
	Comment   string   `json:"comment"`
	Arrows    []string `json:"arrows"`
	Circles   []string `json:"circles"`
	Leaf      bool     `json:"leaf"`
}

// Chapter lists a chapter's nodes in depth-first preorder, main line first.
type Chapter struct {
	Name  string `json:"name"`
	Nodes []Node `json:"nodes"`
}

// File is one side's fixture.
type File struct {
	Chapters []Chapter `json:"chapters"`
	Nodes    int       `json:"nodes"`
	Lines    int       `json:"lines"`
	Cards    int       `json:"cards"`
}

// Load reads testdata/<side>.json next to this file.
func Load(t testing.TB, side string) File {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	data, err := os.ReadFile(filepath.Join(filepath.Dir(here), "testdata", side+".json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return f
}
