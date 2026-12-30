# `make check` is the only gate: CI runs it and nothing else, and the commit
# hook refuses a commit it has not passed on. On a branch of your own, `make
# check-slice` (the same steps, tests only of the packages you changed) is
# enough before a commit; the train and CI run the full `make check`.
# `scripts/wait-check` runs either one and waits for it with a heartbeat.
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
# bin/worktree gives each worktree its own temp folder.
ifdef TMPDIR
export TMPDIR
endif
# `go test -p`: how many packages test at once (Go's default when empty).
CHECK_TEST_P      ?=
TEST_FLAGS        := $(if $(CHECK_TEST_P),-p $(CHECK_TEST_P))

# Generated files: templ views and sqlc queries.
GENERATED = find . -path ./tools -prune -o -type f \
	\( -name '*_templ.go' -o -path './internal/db/sqlcdb/*.go' \) -print | LC_ALL=C sort

# The steps of make check, in order. internal/opstest pins this list and
# what each step runs, so a weaker gate shows up as a failing test.
CHECK_STEPS := hooks generate-check lint nilaway test vuln
# make check-slice: the same steps, but the tests only of the packages that
# hold a changed file, and the ownership check of the worktree's area.
SLICE_STEPS := hooks generate-check lint nilaway test-slice vuln ownership

.PHONY: all check check-slice $(CHECK_STEPS) test-slice ownership generate build image run worker migrate db-up db-down tidy

all: check

## check: the gate. scripts/check-run runs every step, even after one fails,
## keeps each step's log in tmp/check/, ends with "make check: all steps
## passed (<duration>)" and stamps the tree it checked, which is the only
## tree the commit hook lets through. One check at a time per worktree.
check:
	@MAKE='$(MAKE)' scripts/check-run check $(CHECK_STEPS)

## check-slice: the gate for a commit on your own branch. Every step of make
## check on the whole tree, but the tests only of the packages that hold a
## file changed against main (scripts/slice-packages). Same stamp. Ends with
## "make check-slice: all steps passed (<duration>; tests of <n> of <m>
## packages)". Refused under CI and in the train.
check-slice:
	@MAKE='$(MAKE)' scripts/check-run check-slice $(SLICE_STEPS)

## hooks: point git at .githooks (the commit hook). Refuses another setting.
hooks:
	@scripts/install-hooks

## generate: templ and sqlc output.
generate:
	$(GO) tool templ generate -path internal
	$(TOOL) sqlc generate

## generate-check: fail when regenerating changes a generated file, so stale
## generated code never passes. It compares content hashes before and after,
## so it works on a tree with uncommitted changes too. It turns on "stop at
## the first failure" itself: macOS ships GNU Make 3.81, which ignores
## .SHELLFLAGS, and a failed generator would count as "nothing changed".
generate-check:
	@set -euo pipefail; \
	before="$$($(GENERATED) | xargs -r sha256sum)"; \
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
	scripts/slot lint $(TOOL) golangci-lint run ./...

## nilaway: nil-safety analysis of our own packages, generated code left out.
nilaway:
	scripts/slot lint $(TOOL) nilaway \
		-include-pkgs=$(MODULE) \
		-exclude-pkgs=$(MODULE)/internal/db/sqlcdb \
		-exclude-file-docstrings="Code generated,DO NOT EDIT" \
		-test=false \
		./...

## test: every test with the race detector. Database tests use
## TEST_DATABASE_URL (run `make db-up` first).
test:
	scripts/slot test $(GO) test -race -count=1 $(TEST_FLAGS) ./...

## test-slice: the tests of make check-slice, only the packages that hold a
## changed file. The list goes to tmp/check/slice-packages.txt.
test-slice:
	@mkdir -p tmp/check
	@GO='$(GO)' scripts/slice-packages > tmp/check/slice-packages.txt
	@head -n 1 tmp/check/slice-packages.txt
	@pkgs="$$(grep -v '^#' tmp/check/slice-packages.txt || true)"; \
	if [ -z "$$pkgs" ]; then echo "no package holds a changed file; no tests to run"; exit 0; fi; \
	scripts/slot test $(GO) test -race -count=1 $(TEST_FLAGS) $$pkgs

## ownership: the paths this branch changed outside its area (AREA, which
## bin/worktree writes to .env.development). Passes with no area or no
## ownership.txt.
ownership:
	@bin/check-ownership $(AREA)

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
