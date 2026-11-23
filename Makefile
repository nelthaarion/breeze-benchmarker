# Everything runs in containers: no local Go or Node.js needed. Only Docker (with Compose and BuildKit).
#
#   make up           start the dashboard (standalone: it only reads results.json)
#   make bench        benchmark what changed (partial mode); then the dashboard shows the new results
#   make bench-full   benchmark everything from scratch
#
# The benchmark runner is a separate, local-only, one-shot container (profile "bench"). The dashboard
# has no connection to it.
COMPOSE ?= docker compose
BENCH   := $(COMPOSE) --profile bench
RUNFLAGS ?=
ARGS ?=

.PHONY: help setup up down logs bench bench-full bench-dev verify lint export export-file api api-down test
help:
	@sed -n '1,9p' Makefile

setup:
	@test -f .env || { printf 'BENCH_API_TOKEN=%s\n' "$$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')" > .env; echo "wrote .env"; }

# Dashboard only. It works without the runner, the database or Docker access.
up:
	$(COMPOSE) up --build -d dashboard
down:
	$(COMPOSE) --profile bench --profile api down
logs:
	$(COMPOSE) logs -f dashboard

# Benchmarks. Partial mode skips every implementation whose source, kit, dependencies, SQL, settings and
# machine are unchanged, and still picks up new ones. Full mode measures everything. Either way the runner
# starts, benchmarks, publishes results.json and exits; PostgreSQL is stopped again afterwards.
define run_bench
	@$(BENCH) run --build --rm $(RUNFLAGS) runner run $(1); rc=$$?; $(BENCH) stop postgres >/dev/null 2>&1; exit $$rc
endef
bench:
	$(call run_bench,-mode partial $(ARGS))
bench-full:
	$(call run_bench,-mode full $(ARGS))
# A filtered run for development, e.g. make bench-dev ARGS="-frameworks go-gin -endpoints json,query -rounds 1".
# Filtered runs are stored with the run but never published.
bench-dev:
	$(call run_bench,-mode full -no-publish -rounds 1 -capacity-rounds 1 -load-levels 0.8 -duration 15 $(ARGS))

# Anti-cheat check of one implementation, exactly what CI runs: static rules, build, audits and a short
# measured run; exits non-zero on the first thing that is not valid.
#   make verify KIND=framework LANGUAGE=go DIR=gin
verify:
	@test -n "$(KIND)" -a -n "$(LANGUAGE)" -a -n "$(DIR)" || { echo "usage: make verify KIND=framework|orm LANGUAGE=go DIR=name"; exit 2; }
	$(BENCH) run --build --rm --no-deps $(RUNFLAGS) runner validate -kind $(KIND) -language $(LANGUAGE) -dir $(DIR)
	@$(BENCH) run --rm $(RUNFLAGS) runner run -mode full -no-publish -require-valid \
	   -$(if $(filter orm,$(KIND)),orms,frameworks) $(LANGUAGE)-$(DIR) -suites $(if $(filter orm,$(KIND)),orm,framework) \
	   -rounds 1 -capacity-rounds 1 -load-levels 0.5 -duration 12; rc=$$?; $(BENCH) stop postgres >/dev/null 2>&1; exit $$rc

# Static rules for every implementation (no Docker socket or database needed).
lint:
	$(BENCH) run --build --rm --no-deps $(RUNFLAGS) runner validate -all

# Re-render results.json from the stored results (e.g. after updating the dashboard).
export:
	$(BENCH) run --build --rm --no-deps $(RUNFLAGS) runner export
# Copy results.json to ./results/ so a dashboard on another machine can serve it.
export-file:
	@mkdir -p results
	@$(BENCH) run --rm --no-deps -T --entrypoint cat runner /results/results.json > results/results.json && echo "wrote results/results.json"

# Optional HTTP API on 127.0.0.1:8000 (needs BENCH_API_TOKEN from .env). Stop it before `make bench`.
api: setup
	$(COMPOSE) --profile api up --build -d api
api-down:
	$(COMPOSE) --profile api stop api postgres

# Unit tests + go vet for the engine, inside the Go toolchain image.
test:
	docker build --target test ./engine
