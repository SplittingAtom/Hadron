.PHONY: build run dev test migrate-up migrate-down docker-up docker-down clean

DATABASE_URL ?= postgres://hadron:hadron_dev@localhost:18880/hadron?sslmode=disable
PORT ?= 18881

build:
	go build -o bin/hadron ./cmd/hadron

run: build
	DATABASE_URL=$(DATABASE_URL) PORT=$(PORT) ENV=development ./bin/hadron serve

dev:
	DATABASE_URL=$(DATABASE_URL) PORT=$(PORT) ENV=development go run ./cmd/hadron serve

test:
	go test ./... -v -count=1

migrate-up:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/hadron migrate up

migrate-down:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/hadron migrate down

docker-up:
	docker compose up -d

docker-down:
	docker compose down

clean:
	rm -rf bin/
