.PHONY: build build-full release run dev test test-integration migrate-up migrate-down docker-up docker-down bench-chart clean

DATABASE_URL ?= postgres://hadron:hadron_dev@localhost:18880/hadron?sslmode=disable
PORT ?= 18881

VERSION ?= dev
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
LDFLAGS = -X github.com/splittingatom/hadron/internal/version.Version=$(VERSION) -X github.com/splittingatom/hadron/internal/version.Commit=$(COMMIT)

# CLI binary; no web/dist needed (the API serves no SPA).
build:
	go build -ldflags "$(LDFLAGS)" -o bin/hadron ./cmd/hadron

# Full binary with the embedded web UI (run `npm run build` in web/ first).
build-full:
	go build -tags embedspa -ldflags "$(LDFLAGS)" -o bin/hadron ./cmd/hadron

# Cross-compiled CLI binaries for distribution (bin/release/).
release:
	sh scripts/release.sh

run: build
	DATABASE_URL=$(DATABASE_URL) PORT=$(PORT) ENV=development ./bin/hadron serve

dev:
	DATABASE_URL=$(DATABASE_URL) PORT=$(PORT) ENV=development go run ./cmd/hadron serve

test:
	go test ./... -v -count=1 -timeout 20m

# API integration tests against a throwaway PostgreSQL container (Docker only,
# no local Go toolchain needed). Pass extra flags with ARGS="-run TestAuthMatrix".
test-integration:
	sh scripts/test-integration.sh $(ARGS)

migrate-up:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/hadron migrate up

migrate-down:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/hadron migrate down

docker-up:
	docker compose up -d

docker-down:
	docker compose down

# The chart cannot read files outside its folder, so it has copies of the benchmark scripts.
# Run this after changing one in test/bench; charts/hadron/tests/render.sh fails when they differ.
BENCH_FILES = benchmarks.json browser.mjs measure.mjs read.mjs results.mjs store.mjs
bench-chart:
	mkdir -p charts/hadron/bench
	cp $(addprefix test/bench/,$(BENCH_FILES)) charts/hadron/bench/

clean:
	rm -rf bin/
