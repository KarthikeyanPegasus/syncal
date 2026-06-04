# Makefile for CalSync Distributed Calendar Sync & Scheduling Platform

.PHONY: help build up down restart logs logs-api ps test clean clean-local build-local web \
        start-ui start-backend infra infra-down \
        docker-login docker-build docker-push docker-release docker-build-push

# ── Tunnel URL for webhook registration ──────────────────────────────────────
# API now handles both REST and webhook ingress on the same port.
# Point your tunnel at port 8080:
#   WEBHOOK_BASE_URL=https://xxx.loca.lt make start-backend
WEBHOOK_BASE_URL ?= http://localhost:8080
ADMIN_KEY           ?= admin@123
APPONTY_ONLY_LOGIN  ?= false

# ── Registry ──────────────────────────────────────────────────────────────────
REGISTRY        ?= technotech001
BACKEND_IMAGE   := $(REGISTRY)/syncal-backend
FRONTEND_IMAGE  := $(REGISTRY)/syncal-frontend
# Override TAG at the command line, e.g.: make docker-release TAG=v1.2.3
TAG             ?= latest

help:
	@echo "======================================================================="
	@echo "                    CalSync Infrastructure CLI                         "
	@echo "======================================================================="
	@echo "Dev workflow:"
	@echo "  make start-backend              Start infra + unified API server locally"
	@echo "  WEBHOOK_BASE_URL=https://x.loca.lt make start-backend"
	@echo "                                  Same but with a public tunnel URL"
	@echo "  make start-ui                   Start React frontend (hot reload)"
	@echo ""
	@echo "Infrastructure:"
	@echo "  make infra                      Start db + redis + kafka only"
	@echo "  make infra-down                 Stop infra containers"
	@echo "  make up                         Start ALL containers (Docker builds)"
	@echo "  make down                       Stop all containers"
	@echo "  make restart                    down + up"
	@echo ""
	@echo "Builds:"
	@echo "  make build                      Build Docker images (compose)"
	@echo "  make build-local                Compile Go binary into backend/bin/"
	@echo ""
	@echo "Registry ($(REGISTRY)):"
	@echo "  make docker-login               Log in to Docker Hub as $(REGISTRY)"
	@echo "  make docker-build               Build backend + frontend images"
	@echo "  make docker-push                Push already-built images to registry"
	@echo "  make docker-release             login + build + push  (one-shot)"
	@echo "  make docker-build-push          Multi-arch build & push via buildx"
	@echo "  TAG=v1.2.3 make docker-release  Release a specific version tag"
	@echo ""
	@echo "Logs:"
	@echo "  make logs                       Tail all container logs"
	@echo "  make logs-api                   Tail API server logs"
	@echo ""
	@echo "Ops:"
	@echo "  make ps                         Show container status"
	@echo "  make test                       Run Go unit tests"
	@echo "  make clean                      Stop containers + delete volumes"
	@echo "  make clean-local                Remove compiled binaries"
	@echo "  make web                        Print all service URLs"
	@echo "======================================================================="

# ── Docker compose shortcuts ──────────────────────────────────────────────────

build:
	@echo "Building CalSync Docker image..."
	docker compose build

up:
	@echo "Starting all CalSync containers..."
	docker compose up -d
	@echo "Done. Run 'make web' to see URLs or 'make logs' to tail output."

down:
	@echo "Stopping CalSync containers..."
	docker compose down

restart: down up

# Start only the infrastructure services needed by local Go processes.
infra:
	@echo "Starting infrastructure (db, redis, kafka)..."
	docker compose up -d db redis kafka

infra-down:
	@echo "Stopping infrastructure containers..."
	docker compose stop db redis kafka

# ── Logs ─────────────────────────────────────────────────────────────────────

logs:
	docker compose logs -f

logs-api:
	docker compose logs -f api

ps:
	docker compose ps

# ── Tests ─────────────────────────────────────────────────────────────────────

test:
	@echo "Running backend Go tests..."
	cd backend && go test -v ./...

# ── Clean ─────────────────────────────────────────────────────────────────────

clean:
	@echo "Removing containers, volumes, and orphans..."
	docker compose down -v --remove-orphans

clean-local:
	@echo "Removing local compiled binaries..."
	rm -rf backend/bin/
	@echo "Done. Use 'make build-local' to rebuild."

# ── Local dev builds ──────────────────────────────────────────────────────────

build-local:
	@echo "Compiling Go services into backend/bin/ ..."
	mkdir -p backend/bin
	cd backend && go build -o bin/api  ./cmd/api
	cd backend && go build -o bin/cron ./cmd/cron
	@echo "Built: backend/bin/{api,cron}"

# ── Primary dev entry points ──────────────────────────────────────────────────

start-backend:
	@echo "Starting CalSync backend (infra via Docker, API via go run)..."
	@WEBHOOK_BASE_URL=$(WEBHOOK_BASE_URL) ADMIN_KEY=$(ADMIN_KEY) APPONTY_ONLY_LOGIN=$(APPONTY_ONLY_LOGIN) bash backend/dev.sh

start-ui:
	@echo "Starting React Frontend Dashboard..."
	cd frontend && npm run dev

# ── URLs ─────────────────────────────────────────────────────────────────────

web:
	@echo "======================================================================="
	@echo "                 CalSync Local Service URLs                            "
	@echo "======================================================================="
	@echo "  REST API + Ingress  : http://localhost:8080  <-- tunnel target"
	@echo "  React Dashboard     : http://localhost:3000"
	@echo "  PostgreSQL          : localhost:5431"
	@echo "  Redis               : localhost:6379"
	@echo "  Kafka (host)        : localhost:9092"
	@echo ""
	@echo "  Tunnel command:  npx localtunnel --port 8080"
	@echo "  Then run:        WEBHOOK_BASE_URL=https://<url>.loca.lt make start-backend"
	@echo ""
	@echo "  Admin bootstrap key : $(ADMIN_KEY)"
	@echo "  Setup first admin   : POST /api/rbac/setup-admin"
	@echo "                        {\"admin_key\":\"$(ADMIN_KEY)\",\"email\":\"you@appointy.com\"}"
	@echo "======================================================================="

# ── Registry image build & push ───────────────────────────────────────────────

docker-login:
	@echo "Logging in to Docker Hub as $(REGISTRY)..."
	docker login --username $(REGISTRY)

docker-build:
	@echo "Building $(BACKEND_IMAGE):$(TAG) ..."
	docker build --platform linux/amd64 -t $(BACKEND_IMAGE):$(TAG) ./backend
	@echo "Building $(FRONTEND_IMAGE):$(TAG) ..."
	docker build --platform linux/amd64 -t $(FRONTEND_IMAGE):$(TAG) ./frontend
	@echo "Done. Images:"
	@echo "  $(BACKEND_IMAGE):$(TAG)"
	@echo "  $(FRONTEND_IMAGE):$(TAG)"

docker-push:
	@echo "Pushing $(BACKEND_IMAGE):$(TAG) ..."
	docker push $(BACKEND_IMAGE):$(TAG)
	@echo "Pushing $(FRONTEND_IMAGE):$(TAG) ..."
	docker push $(FRONTEND_IMAGE):$(TAG)
	@echo "Push complete."

docker-release: docker-login docker-build docker-push
	@echo "Release $(TAG) published to $(REGISTRY)."

# Multi-arch (linux/amd64 + linux/arm64) via buildx — requires 'docker buildx create --use'
docker-build-push:
	@echo "Multi-arch build & push for backend ..."
	docker buildx build --platform linux/amd64,linux/arm64 \
		-t $(BACKEND_IMAGE):$(TAG) \
		--push ./backend
	@echo "Multi-arch build & push for frontend ..."
	docker buildx build --platform linux/amd64,linux/arm64 \
		-t $(FRONTEND_IMAGE):$(TAG) \
		--push ./frontend
	@echo "Multi-arch release $(TAG) published."
