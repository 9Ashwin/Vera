#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

FORCE_BUILD=0
SKIP_BUILD=0
RUN_BENCH=0
PW_ARGS=()

while (($# > 0)); do
  case "$1" in
    --build)
      FORCE_BUILD=1
      shift
      ;;
    --skip-build)
      SKIP_BUILD=1
      shift
      ;;
    --bench)
      RUN_BENCH=1
      shift
      ;;
    --)
      shift
      PW_ARGS+=("$@")
      break
      ;;
    *)
      PW_ARGS+=("$1")
      shift
      ;;
  esac
done

E2E_LLM_PORT="${E2E_LLM_PORT:-18099}"
E2E_COMMERCE_PORT="${E2E_COMMERCE_PORT:-18090}"
E2E_API_PORT="${E2E_API_PORT:-18088}"
E2E_VISITOR_PORT="${E2E_VISITOR_PORT:-15173}"
E2E_DESK_PORT="${E2E_DESK_PORT:-15174}"

VERA_TEST_DB_NAME="${VERA_TEST_DB_NAME:-vera_e2e}"
VERA_TEST_REDIS_DB="${VERA_TEST_REDIS_DB:-3}"

LOG_DIR="${ROOT_DIR}/.local/e2e-logs"
mkdir -p "$LOG_DIR"

PIDS=()

cleanup() {
  local code=$?
  for pid in "${PIDS[@]:-}"; do
    if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
      pkill -P "$pid" 2>/dev/null || true
      kill "$pid" 2>/dev/null || true
    fi
  done
  wait 2>/dev/null || true
  return "$code"
}
trap cleanup EXIT INT TERM

wait_http() {
  local name="$1"
  local url="$2"
  local log_file="$3"
  local attempts="${4:-60}"
  for ((i = 1; i <= attempts; i++)); do
    local code
    code=$(curl -s -o /dev/null -w "%{http_code}" "$url" || echo "000")
    if [[ "$code" == "200" ]]; then
      echo "[e2e] ready: $name ($url)"
      return 0
    fi
    sleep 0.5
  done
  echo "[e2e] FAILED waiting for $name at $url; tail of $log_file:" >&2
  tail -n 60 "$log_file" >&2 || true
  return 1
}

if [[ "$SKIP_BUILD" -eq 0 ]] && { [[ "$FORCE_BUILD" -eq 1 ]] || [[ ! -x ./bin/vera ]] || [[ ! -x ./bin/sample-commerce ]]; }; then
  echo "[e2e] building ./bin/vera and ./bin/sample-commerce..."
  make build-api build-commerce
fi

echo "[e2e] resetting isolated Postgres DB=$VERA_TEST_DB_NAME Redis DB=$VERA_TEST_REDIS_DB..."
VERA_TEST_DB_NAME="$VERA_TEST_DB_NAME" VERA_TEST_REDIS_DB="$VERA_TEST_REDIS_DB" ./scripts/test-db.sh reset

echo "[e2e] starting mock OpenAI LLM on :$E2E_LLM_PORT..."
E2E_LLM_PORT="$E2E_LLM_PORT" node "$ROOT_DIR/scripts/e2e-mock-llm.mjs" >"$LOG_DIR/mock-llm.log" 2>&1 &
PIDS+=("$!")
wait_http "mock-llm" "http://127.0.0.1:${E2E_LLM_PORT}/healthz" "$LOG_DIR/mock-llm.log" 30

echo "[e2e] starting sample-commerce on :$E2E_COMMERCE_PORT..."
VERA_SKIP_DOTENV=1 \
  DB_NAME="$VERA_TEST_DB_NAME" \
  COMMERCE_ADDR=":${E2E_COMMERCE_PORT}" \
  COMMERCE_HMAC_SECRET="vera-e2e-hmac-secret" \
  ./bin/sample-commerce >"$LOG_DIR/commerce.log" 2>&1 &
PIDS+=("$!")
wait_http "sample-commerce" "http://127.0.0.1:${E2E_COMMERCE_PORT}/healthz" "$LOG_DIR/commerce.log" 40

echo "[e2e] starting vera API on :$E2E_API_PORT..."
VERA_SKIP_DOTENV=1 \
  APP_ADDR=":${E2E_API_PORT}" \
  APP_ENV=development \
  AUTO_MIGRATE=true \
  SEED_DEMO_DATA=false \
  DB_HOST="${DB_HOST:-127.0.0.1}" \
  DB_PORT="${DB_PORT:-5433}" \
  DB_USER="${DB_USER:-vera}" \
  DB_PASSWORD="${DB_PASSWORD:-vera}" \
  DB_NAME="$VERA_TEST_DB_NAME" \
  DB_SSLMODE="${DB_SSLMODE:-disable}" \
  REDIS_ADDR="${REDIS_ADDR:-127.0.0.1:6380}" \
  REDIS_DB="$VERA_TEST_REDIS_DB" \
  DISABLE_IM_CHANNELS=true \
  SANDBOX_ENABLED=true \
  SANDBOX_RATE_LIMIT_HOUR=100 \
  SANDBOX_RATE_LIMIT_DAY=200 \
  VISITOR_MSG_RATE_LIMIT_MIN=200 \
  VISITOR_MSG_RATE_LIMIT_DAY=1000 \
  COMMERCE_API_URL="http://127.0.0.1:${E2E_COMMERCE_PORT}" \
  COMMERCE_HMAC_SECRET="vera-e2e-hmac-secret" \
  LLM_PROVIDER=openai_completions \
  LLM_BASE_URL="http://127.0.0.1:${E2E_LLM_PORT}/v1" \
  LLM_API_KEY="sk-e2e-mock" \
  LLM_PRIMARY_MODEL="e2e-mock-chat" \
  LLM_FAST_MODEL="e2e-mock-chat" \
  LLM_FALLBACK_MODEL="" \
  LLM_EMBEDDING_MODEL="" \
  LLM_RERANK_MODEL="" \
  VISITOR_APP_URL="http://127.0.0.1:${E2E_VISITOR_PORT}" \
  DESK_APP_URL="http://127.0.0.1:${E2E_DESK_PORT}" \
  ./bin/vera >"$LOG_DIR/vera.log" 2>&1 &
PIDS+=("$!")
wait_http "vera" "http://127.0.0.1:${E2E_API_PORT}/readyz" "$LOG_DIR/vera.log" 60

echo "[e2e] starting vite visitor (:$E2E_VISITOR_PORT) and vite desk (:$E2E_DESK_PORT)..."
VITE_APP_MODE=visitor \
  VITE_API_TARGET="http://127.0.0.1:${E2E_API_PORT}" \
  VITE_DESK_URL="http://127.0.0.1:${E2E_DESK_PORT}/desk" \
  pnpm --dir "$ROOT_DIR/web" exec vite --port "$E2E_VISITOR_PORT" --host 127.0.0.1 --strictPort >"$LOG_DIR/visitor.log" 2>&1 &
PIDS+=("$!")

VITE_APP_MODE=desk \
  VITE_API_TARGET="http://127.0.0.1:${E2E_API_PORT}" \
  VITE_VISITOR_URL="http://127.0.0.1:${E2E_VISITOR_PORT}/" \
  pnpm --dir "$ROOT_DIR/web" exec vite --port "$E2E_DESK_PORT" --host 127.0.0.1 --strictPort >"$LOG_DIR/desk.log" 2>&1 &
PIDS+=("$!")

wait_http "vite-visitor" "http://127.0.0.1:${E2E_VISITOR_PORT}/" "$LOG_DIR/visitor.log" 40
wait_http "vite-desk" "http://127.0.0.1:${E2E_DESK_PORT}/desk/login" "$LOG_DIR/desk.log" 40

echo "[e2e] running Playwright test suite..."
VERA_API_URL="http://127.0.0.1:${E2E_API_PORT}" \
  VERA_VISITOR_URL="http://127.0.0.1:${E2E_VISITOR_PORT}" \
  VERA_DESK_URL="http://127.0.0.1:${E2E_DESK_PORT}" \
  pnpm --dir "$ROOT_DIR/web" exec playwright test ${PW_ARGS[@]+"${PW_ARGS[@]}"}

if [[ "$RUN_BENCH" -eq 1 ]]; then
  echo "[e2e] running SSE overhead smoke benchmark against mock LLM stack..."
  python3 "$ROOT_DIR/scripts/bench-sse.py" \
    --url "http://127.0.0.1:${E2E_API_PORT}" \
    --concurrency 2 \
    --requests 4 \
    --sla-ms 5000
fi

echo "[e2e] all browser regression checks passed (logs in $LOG_DIR)"
