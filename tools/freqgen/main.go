// Command freqgen writes how often opponents play each move of a repertoire, from the Lichess opening explorer and
// the user's own games, so the trainer can teach the most likely lines first. It runs from `go generate ./...`:
//
//	LICHESS_TOKEN=... CHESSTRAIN_GAMES=~/Chess/games/*.pgn go generate ./...
//
// LICHESS_TOKEN is a Lichess API token; only positions without Lichess figures yet are looked up, so a rerun after
// editing a study is quick. CHESSTRAIN_GAMES lists PGN files of the user's games (comma-separated, globs allowed);
// in each file the user is the player named in most games. Without either variable the saved figures are kept.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/hperl/chesstrain/internal/freq"
	"github.com/hperl/chesstrain/internal/rep"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "freqgen:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	side := flag.String("side", "", "white or black")
	pgnFile := flag.String("pgn", "", "repertoire PGN")
	out := flag.String("out", "", "frequency JSON to update")
	games := flag.String("games", "", "PGN files of your games, comma-separated, globs allowed")
	ratings := flag.String("ratings", "1400,1600", "Lichess rating bands")
	speeds := flag.String("speeds", "blitz,rapid", "Lichess speeds")
	explorer := flag.String("explorer", "https://explorer.lichess.ovh", "opening explorer URL")
	flag.Parse()
	if *side != "white" && *side != "black" || *pgnFile == "" || *out == "" {
		return errors.New("usage: freqgen -side white|black -pgn study.pgn -out frequency.json [-games a.pgn,b.pgn]")
	}

	data, err := os.ReadFile(*pgnFile)
	if err != nil {
		return err
	}
	r, err := rep.Load(rep.Side(*side), data)
	if err != nil {
		return err
	}
	wanted := freq.Wanted(r)
	old, err := os.ReadFile(*out)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	t, err := freq.Load(old)
	if err != nil {
		return fmt.Errorf("%s: %w", *out, err)
	}

	var own map[string]*freq.Counts
	if *games != "" {
		own = map[string]*freq.Counts{}
		for pattern := range strings.SplitSeq(*games, ",") {
			files, err := filepath.Glob(expandHome(strings.TrimSpace(pattern)))
			if err != nil {
				return err
			}
			if len(files) == 0 {
				return fmt.Errorf("no games match %q", pattern)
			}
			for _, f := range files {
				b, err := os.ReadFile(f)
				if err != nil {
					return err
				}
				n, err := freq.CountOwn(b, rep.Side(*side), wanted, own)
				if err != nil {
					return fmt.Errorf("%s: %w", f, err)
				}
				fmt.Fprintf(os.Stderr, "%s: %d %s games from %s\n", *out, n, *side, filepath.Base(f))
			}
		}
	}
	src := freq.Source{Ratings: *ratings, Speeds: *speeds}
	t.Sync(wanted, src, own)

	save := func() error {
		b, err := t.Marshal()
		if err != nil {
			return err
		}
		if string(b) == string(old) {
			return nil
		}
		old = b
		return os.WriteFile(*out, b, 0o644)
	}
	missing := t.Missing()
	token := os.Getenv("LICHESS_TOKEN")
	if token == "" {
		if len(missing) > 0 {
			fmt.Fprintf(os.Stderr, "%s: LICHESS_TOKEN not set, %d positions keep no Lichess figures\n", *out, len(missing))
		}
		return save()
	}
	ex := &freq.Explorer{BaseURL: *explorer, Token: token, Source: src}
	for i, key := range missing {
		c, err := ex.Fetch(ctx, key)
		if err != nil {
			return errors.Join(err, save()) // keep what was fetched; a rerun continues
		}
		p := t.Positions[key]
		p.DB = &c
		t.Positions[key] = p
		if (i+1)%100 == 0 {
			fmt.Fprintf(os.Stderr, "%s: %d/%d positions from the explorer\n", *out, i+1, len(missing))
			if err := save(); err != nil {
				return err
			}
		}
	}
	return save()
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}
