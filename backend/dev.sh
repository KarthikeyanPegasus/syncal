#!/bin/bash
# CalSync Backend — local development runner
# Run via:  make start-backend
#           WEBHOOK_BASE_URL=https://xxx.loca.lt make start-backend

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COMPOSE_FILE="$SCRIPT_DIR/../docker-compose.yml"

# ── Env defaults ──────────────────────────────────────────────────────────────
export DATABASE_URL="${DATABASE_URL:-postgres://postgres:postgres@localhost:5431/syncal?sslmode=disable}"
export REDIS_ADDR="${REDIS_ADDR:-localhost:6379}"
export KAFKA_BROKER="${KAFKA_BROKER:-localhost:9092}"
export CADENCE_SERVICE_ADDR="${CADENCE_SERVICE_ADDR:-dev-cadence.auenkr.com:7933}"
export CADENCE_DOMAIN="${CADENCE_DOMAIN:-karthik-appointy-com}"
export CADENCE_TASK_LIST="${CADENCE_TASK_LIST:-syncal-task-list}"
# Point your tunnel at port 8080 — the API now also handles webhook ingress.
# Example:  npx localtunnel --port 8080
#           WEBHOOK_BASE_URL=https://xxx.loca.lt make start-backend
export WEBHOOK_BASE_URL="${WEBHOOK_BASE_URL:-http://localhost:8080}"
export ADMIN_KEY="${ADMIN_KEY:-admin@123}"
export APPOINTY_ONLY_LOGIN="${APPOINTY_ONLY_LOGIN:-false}"
# Pinned dev key — 64 hex chars (32 bytes). Must stay constant so credentials
# stored in the local DB can always be decrypted across server restarts.
# Never use this value in production; set SYNCAL_MASTER_KEY to a real secret.
export SYNCAL_MASTER_KEY="${SYNCAL_MASTER_KEY:-73796e63616c2d6465762d6f6e6c792d33322d627974652d6b65792121212121}"

# ── Step 1: Start infrastructure ─────────────────────────────────────────────
echo "======================================================================="
echo "  Step 1/3 — Starting infrastructure (db · redis · kafka)"
echo "======================================================================="
docker compose -f "$COMPOSE_FILE" up -d db redis kafka
echo ""

# ── Step 2: Wait for each service to report healthy ──────────────────────────
echo "  Step 2/3 — Waiting for services to be healthy..."

wait_healthy() {
    local name="$1"
    local max_wait=120
    local elapsed=0
    printf "    %-18s " "$name"
    until [ "$(docker inspect --format='{{.State.Health.Status}}' "$name" 2>/dev/null)" = "healthy" ]; do
        if [ "$elapsed" -ge "$max_wait" ]; then
            echo ""
            echo "ERROR: $name did not become healthy within ${max_wait}s."
            echo "       Check logs with: docker compose logs $name"
            exit 1
        fi
        printf "."
        sleep 3
        elapsed=$((elapsed + 3))
    done
    echo " ready"
}

wait_healthy syncal-postgres
wait_healthy syncal-redis
wait_healthy kafka
echo ""

# ── Step 3: Launch the unified API server ────────────────────────────────────
echo "  Step 3/3 — Starting Go services..."
echo ""
echo "  WEBHOOK_BASE_URL : $WEBHOOK_BASE_URL"
echo "  KAFKA_BROKER     : $KAFKA_BROKER"
echo "  DATABASE_URL     : $DATABASE_URL"
echo ""

trap 'echo ""; echo "Shutting down..."; kill $(jobs -p) 2>/dev/null; wait' INT TERM EXIT

cd "$SCRIPT_DIR"

echo "  -> [api] REST API · ingress · consumer · worker · outbound  (port 8080)"
PORT=8080 go run cmd/api/main.go 2>&1 | sed 's/^/[api] /' &

echo ""
echo "======================================================================="
echo "  Server running. Ctrl-C to stop."
echo ""
echo "  REST API + Ingress : http://localhost:8080"
echo "  Dashboard          : http://localhost:3000  (run 'make start-ui' separately)"
echo "======================================================================="
echo ""

wait
