FIXTURE = uv run -q --with chess python tools/pgn_fixture.py

.PHONY: fixture test build

fixture:
	$(FIXTURE) white repertoire/white.pgn > internal/fixture/testdata/white.json
	$(FIXTURE) black repertoire/black.pgn > internal/fixture/testdata/black.json

test:
	go test ./...

build:
	go build -o bin/trainer .
