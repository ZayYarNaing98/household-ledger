# Load .env if it exists, and export its variables to every command.
ifneq (,$(wildcard .env))
include .env
export
endif

.PHONY: up test lint build migrate init docker clean

# make mangles # and $ in values from .env, so let compose read the password
# from .env itself.
COMPOSE = env -u POSTGRES_PASSWORD docker compose

up: ## start the app and PostgreSQL in Docker, or stop them if the app is running
	@if [ -n "$$($(COMPOSE) ps -q app)" ]; then \
		$(COMPOSE) down && echo "Stopped. Your data is kept. Run 'make up' to start again."; \
	else \
		$(COMPOSE) up -d --build && echo "Running at http://localhost:$(or $(PORT),8080). Run 'make up' again to stop."; \
	fi

test: ## run all tests with the race detector
	go test -race ./...

lint: ## vet and staticcheck
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...

build: ## build both binaries into ./bin
	CGO_ENABLED=0 go build -o bin/server ./cmd/server
	CGO_ENABLED=0 go build -o bin/hlctl ./cmd/hlctl

migrate: ## apply migrations to the Docker PostgreSQL (the app also does this on start)
	$(COMPOSE) run --rm --build --entrypoint hlctl app migrate

init: ## create a household: make init NAME=Home ADMIN=Alex
	$(COMPOSE) run --rm --build --entrypoint hlctl app init -name "$(NAME)" -admin "$(ADMIN)"

docker: ## build the container image
	docker build -t household-ledger .

clean:
	rm -rf bin data
