#!/usr/bin/env bash
set -euo pipefail

CMD="${1:-ensure}"

VERA_TEST_DB_NAME="${VERA_TEST_DB_NAME:-vera_test}"
VERA_TEST_REDIS_DB="${VERA_TEST_REDIS_DB:-2}"
DB_HOST="${DB_HOST:-127.0.0.1}"
DB_PORT="${DB_PORT:-5433}"
DB_USER="${DB_USER:-vera}"
DB_PASSWORD="${DB_PASSWORD:-vera}"
REDIS_HOST="${REDIS_HOST:-127.0.0.1}"
REDIS_PORT="${REDIS_PORT:-6380}"
PG_CONTAINER="${VERA_PG_CONTAINER:-vera-postgres}"
REDIS_CONTAINER="${VERA_REDIS_CONTAINER:-vera-redis}"

# Hard guard: never drop or flush the primary developer database or Redis DB 0.
guard_destructive() {
  if [[ "$VERA_TEST_DB_NAME" == "vera" || "$VERA_TEST_DB_NAME" == "postgres" || "$VERA_TEST_DB_NAME" == "template0" || "$VERA_TEST_DB_NAME" == "template1" ]]; then
    echo "Refusing destructive operation on protected PostgreSQL database: $VERA_TEST_DB_NAME" >&2
    exit 1
  fi
  if [[ "$VERA_TEST_REDIS_DB" == "0" ]]; then
    echo "Refusing Redis FLUSHDB on protected Redis DB 0" >&2
    exit 1
  fi
}

if ! [[ "$VERA_TEST_DB_NAME" =~ ^[a-zA-Z_][a-zA-Z0-9_]*$ ]]; then
  echo "Invalid VERA_TEST_DB_NAME: $VERA_TEST_DB_NAME" >&2
  exit 1
fi
if ! [[ "$VERA_TEST_REDIS_DB" =~ ^[0-9]+$ ]]; then
  echo "Invalid VERA_TEST_REDIS_DB: $VERA_TEST_REDIS_DB" >&2
  exit 1
fi

run_psql() {
  local target_db="$1"
  shift
  if command -v psql >/dev/null 2>&1; then
    PGPASSWORD="$DB_PASSWORD" psql -h "$DB_HOST" -p "$DB_PORT" -U "$DB_USER" -d "$target_db" -v ON_ERROR_STOP=1 "$@"
  elif command -v docker >/dev/null 2>&1 && docker ps --format '{{.Names}}' | grep -qx "$PG_CONTAINER"; then
    docker exec -i "$PG_CONTAINER" psql -U "$DB_USER" -d "$target_db" -v ON_ERROR_STOP=1 "$@"
  else
    echo "Neither psql CLI nor running Docker container $PG_CONTAINER found" >&2
    exit 1
  fi
}

run_redis() {
  if command -v redis-cli >/dev/null 2>&1; then
    redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" -n "$VERA_TEST_REDIS_DB" "$@"
  elif command -v docker >/dev/null 2>&1 && docker ps --format '{{.Names}}' | grep -qx "$REDIS_CONTAINER"; then
    docker exec -i "$REDIS_CONTAINER" redis-cli -n "$VERA_TEST_REDIS_DB" "$@"
  else
    echo "Neither redis-cli nor running Docker container $REDIS_CONTAINER found" >&2
    exit 1
  fi
}

ensure_db() {
  local exists
  exists=$(run_psql postgres -tAc "SELECT 1 FROM pg_database WHERE datname = '$VERA_TEST_DB_NAME'")
  if [[ "$exists" != "1" ]]; then
    echo "Creating isolated database $VERA_TEST_DB_NAME..."
    run_psql postgres -c "CREATE DATABASE \"$VERA_TEST_DB_NAME\" OWNER \"$DB_USER\";" >/dev/null
  fi
}

reset_db() {
  guard_destructive
  echo "Resetting isolated database $VERA_TEST_DB_NAME and Redis DB $VERA_TEST_REDIS_DB..."
  run_psql postgres -c "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '$VERA_TEST_DB_NAME' AND pid <> pg_backend_pid();" >/dev/null
  run_psql postgres -c "DROP DATABASE IF EXISTS \"$VERA_TEST_DB_NAME\";" >/dev/null
  run_psql postgres -c "CREATE DATABASE \"$VERA_TEST_DB_NAME\" OWNER \"$DB_USER\";" >/dev/null
  run_redis FLUSHDB >/dev/null
}

drop_db() {
  guard_destructive
  echo "Dropping isolated database $VERA_TEST_DB_NAME and flushing Redis DB $VERA_TEST_REDIS_DB..."
  run_psql postgres -c "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '$VERA_TEST_DB_NAME' AND pid <> pg_backend_pid();" >/dev/null
  run_psql postgres -c "DROP DATABASE IF EXISTS \"$VERA_TEST_DB_NAME\";" >/dev/null
  run_redis FLUSHDB >/dev/null
}

case "$CMD" in
  ensure)
    ensure_db
    ;;
  reset)
    reset_db
    ;;
  drop)
    drop_db
    ;;
  *)
    echo "Usage: $0 {ensure|reset|drop}" >&2
    exit 1
    ;;
esac
