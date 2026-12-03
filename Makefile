# Load .env if it exists, and export its variables to every command.
ifneq (,$(wildcard .env))
include .env
export
endif

.PHONY: up down test lint build migrate init docker clean

# make mangles # and $ in values from .env, so let compose read the password
# from .env itself.
COMPOSE = env -u POSTGRES_PASSWORD docker compose

up: ## build and start the app and PostgreSQL in Docker; run again after code changes
	$(COMPOSE) up -d --build
	@for i in $$(seq 20); do \
		addr=$$($(COMPOSE) port app 8080 2>/dev/null); \
		if [ -n "$$addr" ] && curl -fs -o /dev/null "http://$$addr/healthz"; then \
			echo "Running at http://localhost:$(or $(PORT),8080). Run 'make down' to stop."; exit 0; \
		fi; \
		sleep 1; \
	done; \
	$(COMPOSE) logs --tail 5 app; \
	echo "The app did not start (see the log above). Try 'make down', then 'make up'."; exit 1

down: ## stop the app and PostgreSQL; the data is kept
	$(COMPOSE) down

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
