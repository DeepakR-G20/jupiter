.PHONY: all proto proto-lint build test test-go test-python test-frontend \
       lint lint-go lint-python lint-frontend clean dev infra infra-down infra-reset \
       migrate migrate-up migrate-down seed \
       docker-build docker-up docker-down \
       frontend-install frontend-dev frontend-build \
       load-test-smoke load-test \
       run-gateway run-trade run-auth run-position run-marketdata run-recon \
       run-risk-engine run-chat-pricing

# ─── Configuration ────────────────────────────────────────────
GO_SERVICES := gateway trade auth position marketdata recon
PY_SERVICES := risk-engine chat-pricing
ALL_SERVICES := $(GO_SERVICES) $(PY_SERVICES) frontend
DATABASE_URL ?= postgres://jupiter:jupiter_dev@localhost:5432/jupiter?sslmode=disable
REGISTRY ?= ghcr.io
IMAGE_PREFIX ?= $(REGISTRY)/jupiter

# ─── Top-Level Targets ───────────────────────────────────────
all: proto build

# ─── Infrastructure ──────────────────────────────────────────
infra:
	docker compose up -d postgres redis nats

infra-down:
	docker compose down

infra-reset:
	docker compose down -v
	docker compose up -d postgres redis nats

# ─── Protobuf ────────────────────────────────────────────────
proto:
	cd proto && buf generate

proto-lint:
	cd proto && buf lint

# ─── Go Services ─────────────────────────────────────────────
build: $(addprefix build-,$(GO_SERVICES))

build-%:
	cd services/$* && go build -o ../../bin/$* ./cmd/$*/

# ─── Run Individual Services ─────────────────────────────────
run-gateway:
	cd services/gateway && go run ./cmd/gateway/

run-trade:
	cd services/trade && go run ./cmd/trade/

run-auth:
	cd services/auth && go run ./cmd/auth/

run-position:
	cd services/position && go run ./cmd/position/

run-marketdata:
	cd services/marketdata && go run ./cmd/marketdata/

run-recon:
	cd services/recon && go run ./cmd/recon/

run-risk-engine:
	cd services/risk-engine && python -m risk_engine.main

run-chat-pricing:
	cd services/chat-pricing && python -m chat_pricing.main

# ─── Testing ─────────────────────────────────────────────────
test: test-go test-python test-frontend

test-go:
	go test ./services/... -race -v

test-python:
	cd services/risk-engine && python -m pytest tests/ -v
	cd services/chat-pricing && python -m pytest tests/ -v

test-frontend:
	cd frontend && npm test

# ─── Linting ─────────────────────────────────────────────────
lint: lint-go lint-python lint-frontend

lint-go:
	golangci-lint run ./services/...

lint-python:
	cd services/risk-engine && ruff check . && ruff format --check .
	cd services/chat-pricing && ruff check . && ruff format --check .

lint-frontend:
	cd frontend && npx eslint src/ && npx tsc --noEmit

# ─── Database ────────────────────────────────────────────────
migrate: migrate-up

migrate-up:
	@for f in $$(ls migrations/*.up.sql | sort); do \
		echo "Running $$f..."; \
		psql "$(DATABASE_URL)" -f "$$f"; \
	done

migrate-down:
	@latest=$$(ls migrations/*.down.sql | sort -r | head -1); \
	if [ -n "$$latest" ]; then \
		echo "Reverting $$latest..."; \
		psql "$(DATABASE_URL)" -f "$$latest"; \
	else \
		echo "No down migrations found."; \
	fi

seed:
	python3 scripts/seed_instruments.py

# ─── Docker ──────────────────────────────────────────────────
docker-build:
	@for svc in $(GO_SERVICES); do \
		echo "Building $$svc Docker image..."; \
		docker build -t $(IMAGE_PREFIX)/$$svc:latest -f services/$$svc/Dockerfile .; \
	done
	@for svc in $(PY_SERVICES); do \
		echo "Building $$svc Docker image..."; \
		docker build -t $(IMAGE_PREFIX)/$$svc:latest -f services/$$svc/Dockerfile .; \
	done
	@echo "Building frontend Docker image..."
	docker build -t $(IMAGE_PREFIX)/frontend:latest -f frontend/Dockerfile .

docker-up:
	docker compose up -d

docker-down:
	docker compose down

# ─── Frontend ────────────────────────────────────────────────
frontend-install:
	cd frontend && npm install

frontend-dev:
	cd frontend && npm run dev

frontend-build:
	cd frontend && npm run build

# ─── Load Testing ────────────────────────────────────────────
load-test-smoke:
	cd tests/load && k6 run smoke.js

load-test:
	@if [ -z "$(TEST)" ]; then \
		echo "Usage: make load-test TEST=<test-name>"; \
		echo "Available tests: smoke, trade-stress, pricing-stress, chat-stress, soak, spike, breakpoint"; \
		exit 1; \
	fi
	cd tests/load && k6 run $(TEST).js

# ─── Full Dev Environment ────────────────────────────────────
dev: infra migrate-up seed
	@echo "Jupiter infrastructure is ready!"
	@echo "Run individual services with: make run-<service>"

# ─── Clean ───────────────────────────────────────────────────
clean:
	rm -rf bin/
	cd frontend && rm -rf node_modules dist
