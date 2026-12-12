# chesstrain

An opening trainer for two annotated repertoire studies: White (Jobava London) and Black (Accelerated Dragon,
Grünfeld). It walks every line of a study with spaced repetition (FSRS). New moves are taught with their arrows and
comments, due moves are drilled without help, and each line pauses on its final position with the "how to continue"
arrows.

## Run

```sh
go install github.com/hperl/chesstrain@latest   # or: go build in this folder
chesstrain
```

That's all: it serves on `http://127.0.0.1:8090` and opens the browser. If chesstrain is already running, it just
opens the browser and exits.

| Flag           | Default                                                     |
|----------------|-------------------------------------------------------------|
| `--listen`     | `127.0.0.1:8090`                                            |
| `--db`         | macOS: `~/Library/Application Support/chesstrain/trainer.db`; Linux: `$XDG_DATA_HOME/chesstrain/trainer.db` or `~/.local/share/chesstrain/trainer.db` |
| `--white`      | the embedded `repertoire/white.pgn`                         |
| `--black`      | the embedded `repertoire/black.pgn`                         |
| `--no-browser` | off (set it on a server)                                    |

## On the phone

Once, on the Mac (with [Tailscale](https://tailscale.com) running):

```sh
tailscale serve --bg 8090
```

Then open the Mac's tailnet HTTPS address on the phone. Progress lives on the Mac, so the phone and the Mac continue
the same session.

## How training works

- **Home:** per colour, the moves due today, the new moves available today (10 per day by default, adjustable at the
  bottom), and a progress bar per chapter. Tap **Train** for the whole colour or a chapter to train only that one.
- **Learn** (a new move): the move is shown as a pale blue arrow with its arrows, highlights and comments. Play it.
  Shortly afterwards the line comes back once without help, and then the move is learned.
- **Drill** (a due move): just the board. One guess. A wrong move is taken back, the right one is shown with its
  annotations, and the move counts as missed.
- **End of line:** the board stays on the final position with the last comment, your last move's arrows and the
  evaluation. **Next line** goes on; **Review line** steps through the whole line with every comment (arrow keys
  work).

Annotations show only while learning, after a wrong move, at the end of a line and in Review line, never while
drilling. The **Legend** page explains the arrow colours and symbols.

## Updating the repertoire

`repertoire/white.pgn` and `repertoire/black.pgn` are the canonical studies; the old paths in `~/Chess` are symlinks
to them, so the study pipeline writes here. After a change:

```sh
go generate ./...   # refresh the python-chess parity fixtures (needs uv)
go test ./...
go install .        # rebuild with the new embedded studies, then restart chesstrain
```

Progress is kept per position and move, so it survives edits: a removed move's progress is kept (and comes back if the
move returns), and new moves start as new.

## Development

- `internal/pgn`: PGN movetext reader (keeps every NAG, unlike most libraries).
- `internal/rep`: move tree, cards (position + expected move), lines.
- `internal/srs`: FSRS scheduling.
- `internal/store`: SQLite (cards, review log, settings, saved session).
- `internal/train`: the training engine (queue, modes, annotation rule).
- `internal/web`: html/template + htmx fragments; `static/app.js` drives the chessground board.

## Licence

GPL-3.0 (see `LICENSE`). Vendored front-end code is listed in `internal/web/static/vendor/VERSIONS`: chessground is GPL-3.0-or-later, htmx is 0BSD.
