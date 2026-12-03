# Load .env if it exists, and export its variables to every command.
ifneq (,$(wildcard .env))
include .env
export
endif

.PHONY: dev up down test lint build migrate init docker clean

# Build then run (instead of `go run`): `go run` exits with status 1 on
# Ctrl+C, which makes make print an error after a clean shutdown.
dev: ## run the app on :8080 without Docker (SQLite by default)
	@CGO_ENABLED=0 go build -o bin/server ./cmd/server
	./bin/server

# make mangles # and $ in values from .env, so let compose read the password
# from .env itself.
COMPOSE = env -u POSTGRES_PASSWORD docker compose

up: ## build and start the app and PostgreSQL in Docker
	$(COMPOSE) up -d --build

down: ## stop them; the data stays in the db-data volume
	$(COMPOSE) down

test: ## run all tests with the race detector
	go test -race ./...

lint: ## vet and staticcheck
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...

build: ## build both binaries into ./bin
	CGO_ENABLED=0 go build -o bin/server ./cmd/server
	CGO_ENABLED=0 go build -o bin/hlctl ./cmd/hlctl

migrate: ## apply migrations to the configured store (SQLite or PostgreSQL)
	go run ./cmd/hlctl migrate

init: ## create a household: make init NAME=Home ADMIN=Alex
	go run ./cmd/hlctl init -name "$(NAME)" -admin "$(ADMIN)"

docker: ## build the container image
	docker build -t household-ledger .

clean:
	rm -rf bin data
