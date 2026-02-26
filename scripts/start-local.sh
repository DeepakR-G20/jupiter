#!/bin/bash
# Jupiter Local Dev Startup Script
# Usage: ./scripts/start-local.sh
#
# Prerequisites:
#   - Docker running (for PostgreSQL)
#   - Go 1.22+ installed
#   - Python 3.11+ with pip
#   - Node.js 18+ with npm
#   - Set ANTHROPIC_API_KEY in .env for chat pricing to work
#
# This script starts everything needed for end-to-end testing:
#   1. PostgreSQL, Redis, NATS (via docker-compose)
#   2. Database migrations + seed data
#   3. Gateway (Go) on port 8080
#   4. Risk Engine (Python) on port 9005
#   5. Chat Pricing (Python) on port 9006
#   6. Frontend (Vite) on port 3000

set -e

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== Jupiter Local Dev Startup ==="
echo ""

# Load .env
if [ -f .env ]; then
  set -a
  source .env
  set +a
  echo "[ok] Loaded .env"
else
  echo "[warn] No .env file found. Using defaults."
fi

# ─── Step 1: Start Infrastructure ────────────────────────
echo ""
echo "--- Step 1: Starting infrastructure (postgres, redis, nats) ---"
docker compose up -d postgres redis nats 2>/dev/null || {
  echo "[ERROR] Docker compose failed. Is Docker running?"
  echo "  Start Docker Desktop, then run this script again."
  exit 1
}

# Wait for PostgreSQL
echo -n "Waiting for PostgreSQL..."
for i in $(seq 1 30); do
  if pg_isready -h localhost -p 5432 -q 2>/dev/null; then
    echo " ready!"
    break
  fi
  if [ $i -eq 30 ]; then
    echo " timeout. Continuing anyway..."
  fi
  sleep 1
  echo -n "."
done

# ─── Step 2: Migrations + Seed ──────────────────────────
echo ""
echo "--- Step 2: Running migrations ---"
for f in $(ls migrations/*.up.sql 2>/dev/null | sort); do
  echo "  Running $f..."
  psql "${DATABASE_URL:-postgres://jupiter:jupiter_dev@localhost:5432/jupiter?sslmode=disable}" -f "$f" -q 2>/dev/null || true
done

echo ""
echo "--- Step 3: Seeding data ---"
python3 scripts/seed_instruments.py 2>/dev/null || {
  echo "[warn] Seed script failed. Data may already exist."
}

# ─── Step 3: Install Python dependencies ─────────────────
echo ""
echo "--- Step 4: Installing Python dependencies ---"
pip3 install -q -e services/risk-engine 2>/dev/null || pip install -q -e services/risk-engine 2>/dev/null
pip3 install -q -e services/chat-pricing 2>/dev/null || pip install -q -e services/chat-pricing 2>/dev/null
echo "[ok] Python dependencies installed"

# ─── Step 4: Install frontend dependencies ───────────────
echo ""
echo "--- Step 5: Installing frontend dependencies ---"
cd frontend
npm install --silent 2>/dev/null
cd "$ROOT_DIR"
echo "[ok] Frontend dependencies installed"

# ─── Step 5: Start Services ─────────────────────────────
echo ""
echo "=== Starting services ==="
echo ""
echo "Starting Gateway (Go) on :8080..."
cd services/gateway && go run ./cmd/gateway/ &
GATEWAY_PID=$!
cd "$ROOT_DIR"

echo "Starting Risk Engine (Python) on :9005..."
cd services/risk-engine && python -m risk_engine.main &
RISK_PID=$!
cd "$ROOT_DIR"

echo "Starting Chat Pricing (Python) on :9006..."
cd services/chat-pricing && python -m chat_pricing.main &
CHAT_PID=$!
cd "$ROOT_DIR"

sleep 2

echo "Starting Frontend (Vite) on :3000..."
cd frontend && npm run dev &
FRONTEND_PID=$!
cd "$ROOT_DIR"

echo ""
echo "==========================================="
echo "  Jupiter is running!"
echo ""
echo "  Frontend:     http://localhost:3000"
echo "  Gateway API:  http://localhost:8080"
echo "  Risk Engine:  http://localhost:9005"
echo "  Chat Pricing: http://localhost:9006"
echo ""
echo "  Login with:  trader1 / password123"
echo ""
echo "  Press Ctrl+C to stop all services"
echo "==========================================="
echo ""

# Trap Ctrl+C to kill all background processes
cleanup() {
  echo ""
  echo "Stopping services..."
  kill $GATEWAY_PID $RISK_PID $CHAT_PID $FRONTEND_PID 2>/dev/null
  echo "Services stopped."
  exit 0
}
trap cleanup SIGINT SIGTERM

# Wait for any background process to exit
wait
