"""Write the parity fixture for the Go PGN reader and repertoire model.

usage: pgn_fixture.py white|black in.pgn out.json

Run through `go generate ./...` (see internal/fixture/fixture.go).

python-chess is the reference: every node is listed in depth-first preorder (main line first) with its SAN path,
UCI, position keys, NAGs, comment text (arrow/highlight tags removed, whitespace collapsed), arrows and circles.
"""
import json
import re
import sys

import chess
import chess.pgn

TAG = re.compile(r"\[%(?:cal|csl) [^\]]*\]")
SHAPES = re.compile(r"\[%(cal|csl) ([^\]]*)\]")


def key(board):
    return " ".join(board.fen().split()[:4])


def main():
    side, src, dst = sys.argv[1:4]
    own = chess.WHITE if side == "white" else chess.BLACK
    chapters, total, lines, cards = [], 0, 0, set()
    with open(src, encoding="utf-8") as f:
        while (game := chess.pgn.read_game(f)) is not None:
            nodes = []

            def walk(node, path):
                nonlocal total, lines
                for child in node.variations:
                    before = node.board()
                    raw = " ".join(child.comments)
                    arrows, circles = [], []
                    for kind, items in SHAPES.findall(raw):
                        target = arrows if kind == "cal" else circles
                        target.extend(x for x in items.split(",") if x)
                    p = (path + " " + child.san()).strip()
                    nodes.append({
                        "path": p,
                        "uci": child.uci(),
                        "key": key(child.board()),
                        "key_before": key(before),
                        "nags": sorted(child.nags),
                        "comment": " ".join(TAG.sub("", raw).split()),
                        "arrows": arrows,
                        "circles": circles,
                        "leaf": not child.variations,
                    })
                    total += 1
                    if not child.variations:
                        lines += 1
                    if before.turn == own:
                        cards.add((key(before), child.uci()))
                    walk(child, p)

            walk(game, "")
            chapters.append({"name": game.headers["Event"], "nodes": nodes})
    with open(dst, "w", encoding="utf-8") as out:
        json.dump({"chapters": chapters, "nodes": total, "lines": lines, "cards": len(cards)},
                  out, ensure_ascii=False, indent=None)
        out.write("\n")


if __name__ == "__main__":
    main()
