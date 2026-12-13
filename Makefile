.PHONY: db-up db-down api worker web test-go build-go sqlc

db-up:
	docker compose up -d postgres

db-down:
	docker compose down

api:
	cd backend && go run ./cmd/api

worker:
	cd backend && go run ./cmd/worker

web:
	pnpm --filter web dev

test-go:
	cd backend && go test -race ./...

build-go:
	cd backend && go build -o bin/api ./cmd/api && go build -o bin/worker ./cmd/worker

sqlc:
	cd backend && sqlc generate
