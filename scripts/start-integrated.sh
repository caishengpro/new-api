#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
NEWAPI_PORT="${NEWAPI_PORT:-3000}"
CODEX_PORT="${CODEX_PORT:-3001}"

NEWAPI_DATA="${NEWAPI_DATA:-$ROOT/.data/new-api}"
CODEX_DATA="${CODEX_DATA:-$ROOT/.data/codex2api}"
mkdir -p "$NEWAPI_DATA" "$CODEX_DATA"

# codex2api: upstream supplier pool (/admin, /v1)
(
  cd "$ROOT/codex2api"
  CODEX_PORT="$CODEX_PORT" \
  CODEX_BIND="${CODEX_BIND:-0.0.0.0}" \
  DATABASE_DRIVER="${CODEX_DATABASE_DRIVER:-sqlite}" \
  DATABASE_PATH="${CODEX_DATABASE_PATH:-$CODEX_DATA/codex2api.db}" \
  CACHE_DRIVER="${CODEX_CACHE_DRIVER:-memory}" \
  "${CODEX_BIN:-$ROOT/codex2api/codex2api-server}" || true
) &
CODEX_PID=$!

# new-api: C-end gateway and admin (/dashboard, /v1)
(
  cd "$ROOT"
  PORT="$NEWAPI_PORT" \
  SQLITE_PATH="${NEWAPI_SQLITE_PATH:-$NEWAPI_DATA/one-api.db}" \
  SESSION_SECRET="${SESSION_SECRET:-change-this-session-secret}" \
  "${NEWAPI_BIN:-$ROOT/new-api-server}" || true
) &
NEWAPI_PID=$!

cleanup() {
  kill "$CODEX_PID" "$NEWAPI_PID" 2>/dev/null || true
}
trap cleanup INT TERM EXIT
wait
