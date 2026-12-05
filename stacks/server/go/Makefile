# `make check` is the only gate: CI runs it and nothing else, and the commit
# hook refuses a commit it has not passed on. Run it before every commit.
#
# Tools are pinned in go.mod (templ, so the generator and the runtime match)
# and in tools/go.mod (everything else) and run through `go tool`, so only Go
# and Docker need installing. The Go version is the one in .tool-versions;
# go.mod's go line says the same (internal/opstest checks).

SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c

GO     ?= go
TOOL   := $(GO) tool -modfile=tools/go.mod
MODULE := $(shell $(GO) list -m)

# Your own local settings (copy .env.development.example; git ignores the
# copy). Make reads it for the variables below. The app reads it too, when it
# runs on your machine (cmd/server/main.go).
-include .env.development

# The local Postgres from docker-compose.yml (`make db-up`). CI sets its own.
DB_PORT           ?= 54329
PG_URL            ?= postgres://app:app@localhost:$(DB_PORT)
TEST_DATABASE_URL ?= $(PG_URL)/app?sslmode=disable
DATABASE_URL      ?= $(PG_URL)/app?sslmode=disable
PORT              ?= 8080
# `make worker` answers /up here, so it can run next to `make run`.
WORKER_PORT       ?= 8081
# The tag `make image` gives the local image.
IMAGE             ?= app:dev
export TEST_DATABASE_URL DB_PORT
ifdef TEST_DB_PREFIX
export TEST_DB_PREFIX
endif

# Generated files: templ views and sqlc queries.
GENERATED = find . -path ./tools -prune -o -type f \
	\( -name '*_templ.go' -o -path './internal/db/sqlcdb/*.go' \) -print | LC_ALL=C sort

# The steps of make check, in order. internal/opstest pins this list and
# what each step runs, so a weaker gate shows up as a failing test.
CHECK_STEPS := hooks generate-check lint nilaway test vuln

.PHONY: all check $(CHECK_STEPS) generate build image run worker migrate db-up db-down tidy

all: check

## check: the gate. Ends with "make check: all steps passed" and stamps the
## tree it checked, which is the only tree the commit hook lets through.
check:
	@scripts/check-stamp begin
	@for step in $(CHECK_STEPS); do \
		echo "== make $$step"; \
		$(MAKE) --no-print-directory $$step; \
	done
	@scripts/check-stamp end
	@echo "make check: all steps passed"

## hooks: point git at .githooks (the commit hook). Refuses another setting.
hooks:
	@scripts/install-hooks

## generate: templ and sqlc output.
generate:
	$(GO) tool templ generate -path internal
	$(TOOL) sqlc generate

## generate-check: fail when regenerating changes a generated file, so stale
## generated code never passes. It compares content hashes before and after,
## so it works on a tree with uncommitted changes too.
generate-check:
	@before="$$($(GENERATED) | xargs -r sha256sum)"; \
	$(MAKE) --no-print-directory generate >/dev/null; \
	after="$$($(GENERATED) | xargs -r sha256sum)"; \
	if [[ "$$before" != "$$after" ]]; then \
		echo "generated code was stale; regenerated files:"; \
		diff <(echo "$$before") <(echo "$$after") || true; \
		echo "stage the regenerated files and run make check again"; \
		exit 1; \
	fi; \
	echo "generated code is up to date"

## lint: golangci-lint (config in .golangci.yml).
lint:
	$(TOOL) golangci-lint run ./...

## nilaway: nil-safety analysis of our own packages, generated code left out.
nilaway:
	$(TOOL) nilaway \
		-include-pkgs=$(MODULE) \
		-exclude-pkgs=$(MODULE)/internal/db/sqlcdb \
		-exclude-file-docstrings="Code generated,DO NOT EDIT" \
		-test=false \
		./...

## test: every test with the race detector. Database tests use
## TEST_DATABASE_URL (run `make db-up` first).
test:
	$(GO) test -race -count=1 ./...

## vuln: known vulnerabilities in code the app can reach.
vuln:
	$(TOOL) govulncheck ./...

## build: the binary, as ./server (git ignores it).
build:
	$(GO) build -o server ./cmd/server

## image: build the container image the way the pipeline does, and load it
## into the local Docker as $(IMAGE).
image:
	DOCKER_ARGS='--load --tag $(IMAGE)' ./build.sh

## run: the local dev server on http://localhost:$(PORT), on the local
## Postgres. Run `make migrate` first: the server never migrates.
run:
	DATABASE_URL='$(DATABASE_URL)' PORT=$(PORT) $(GO) run ./cmd/server

## worker: the local job queue worker, on the same Postgres. It answers /up
## on $(WORKER_PORT).
worker:
	DATABASE_URL='$(DATABASE_URL)' PORT=$(WORKER_PORT) $(GO) run ./cmd/server worker

## migrate: apply the migrations to the local Postgres, the way the deploy's
## migrations job does.
migrate:
	DATABASE_URL='$(DATABASE_URL)' $(GO) run ./cmd/server migrate

## db-up, db-down: the local Postgres (docker compose).
db-up:
	docker compose up -d --wait db

db-down:
	docker compose down

tidy:
	$(GO) mod tidy
	cd tools && $(GO) mod tidy
