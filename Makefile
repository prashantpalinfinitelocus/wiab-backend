.PHONY: help build run test vet fmt db-up db-down docker-up e2e
.DEFAULT_GOAL := help

APP := wiab-be

help: ## Show this help
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the binary into bin/
	go build -trimpath -o bin/$(APP) ./cmd/api

run: ## Run the API with .env (start the database first: make db-up)
	go run ./cmd/api server

test: ## Domain rules, game engine and architecture checks
	go test -race -count=1 ./...

vet: ## go vet
	go vet ./...

fmt: ## gofmt
	gofmt -s -w .

db-up: ## Start only the database container
	docker compose up -d db

db-down: ## Stop the database container
	docker compose stop db

docker-up: ## Build and start database and API
	docker compose up -d --build

e2e: ## End-to-end API run against BASE_URL (default http://localhost:8130)
	python3 scripts/e2e.py
