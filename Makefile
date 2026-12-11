SHELL := /bin/bash
.DEFAULT_GOAL := help
COMPOSE := docker compose
ALL := $(COMPOSE) --profile '*'

.PHONY: help local-up local-up-all local-down local-restart local-ps local-logs logs local-urls local-reset \
	migrate-up migrate-down migrate-new db redis sqlc lint test check demo owner reset-mfa

help: ## List all commands
	@awk -F':.*## ' '/^[a-z-]+:.*## /{printf "  make %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.env:
	@cp .env.example .env && echo "Created .env from .env.example"

# Created here so Docker doesn't create it as root.
frontend/node_modules:
	@mkdir -p $@

local-up: .env frontend/node_modules ## Start everything, migrate, print the URLs
	@$(COMPOSE) up -d --wait postgres
	@$(MAKE) -s migrate-up
	@$(COMPOSE) up -d --build --wait --wait-timeout 600
	@tools/urls

local-up-all: local-up ## local-up plus the DB browser and job dashboard
	@$(COMPOSE) --profile extra up -d --wait

local-down: .env ## Stop everything (data kept)
	@$(ALL) down

local-restart: local-down ## Stop, then start
	@$(MAKE) -s local-up

local-ps: .env ## Status of each container
	@$(ALL) ps -a

local-logs: .env ## Follow all logs
	@$(COMPOSE) logs -f --tail 100

logs: .env ## Follow one service: make logs s=api
	@$(COMPOSE) logs -f --tail 100 $(s)

local-urls: .env ## Print the URL table
	@tools/urls

local-reset: .env ## DELETE all local data (asks first)
	@read -r -p "This deletes the local database, Redis and caches. Type yes: " a && [ "$$a" = yes ] \
		&& $(ALL) down -v || echo "Cancelled."

migrate-up: .env ## Apply new migrations
	@$(COMPOSE) run --rm migrate up
	@$(COMPOSE) exec -T postgres sh -c 'psql -q -v ON_ERROR_STOP=1 -U $$POSTGRES_USER $$POSTGRES_DB' <tools/local-roles.sql

migrate-down: .env ## Undo the last migration
	@$(COMPOSE) run --rm migrate down 1

migrate-new: ## New migration: make migrate-new name=add_x
	@[[ "$(name)" =~ ^[a-z0-9_]+$$ ]] || { echo "Usage: make migrate-new name=add_x"; exit 1; }
	@docker run --rm -u "$$(id -u):$$(id -g)" -v "$(CURDIR)/backend/migrations:/migrations" \
		migrate/migrate:v4.20.1 create -ext sql -dir /migrations -seq "$(name)"

db: .env ## Open psql
	@$(COMPOSE) exec postgres sh -c 'psql -U $$POSTGRES_USER $$POSTGRES_DB'

redis: .env ## Open redis-cli
	@$(COMPOSE) exec redis redis-cli

owner: .env ## First console Owner: make owner email=x@y.com name="Full Name"
	@$(COMPOSE) exec -T api go run ./cmd/hms platform:create-owner -email "$(email)" -name "$(name)"

reset-mfa: .env ## New sign-in setup for a team member: make reset-mfa email=x@y.com
	@$(COMPOSE) exec -T api go run ./cmd/hms platform:reset-mfa -email "$(email)"

sqlc: ## Generate Go from SQL
	@docker run --rm -u "$$(id -u):$$(id -g)" -v "$(CURDIR)/backend:/src" -w /src sqlc/sqlc:1.31.1 generate

lint: .env ## Go and frontend lint
	@tools/check go-lint web-lint

test: .env ## Go and frontend tests, type-check
	@tools/check migrations go-tests web-tests web-types

check: .env ## Everything: must pass before a step is done
	@tools/check

demo: .env ## Serve the HTML demo for comparison
	@. ./.env && echo "Demo: http://localhost:$$DEMO_PORT (Ctrl+C stops it)" \
		&& python3 -m http.server "$$DEMO_PORT" --bind 127.0.0.1 -d demo >/dev/null 2>&1
