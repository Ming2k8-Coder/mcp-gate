#!/usr/bin/env bash
set -euo pipefail

# Build bin/swarm-gate-next, run smoke gates, back up prod binary (*.prev),
# and atomically swap into INSTALL_PATH (default: ~/.local/bin/swarm-gate).

INSTALL_PATH="${INSTALL_PATH:-$HOME/.local/bin/swarm-gate}"
CANDIDATE="bin/swarm-gate-next"
TMP_PROJ="$(mktemp -d /tmp/swarm-gate-smoke-XXXXXX)"
trap 'rm -rf "$TMP_PROJ"' EXIT

echo "[1/5] go vet ./..."
go vet ./...

echo "[2/5] go test -race -count=1 ./..."
go test -race -count=1 ./...

echo "[3/5] Build static candidate -> $CANDIDATE"
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=0.2.0 -extldflags '-static'" -o "$CANDIDATE" ./cmd/swarm-gate

echo "[4/5] Smoke-check candidate (snapshot, stdio, cli board status)"
"$CANDIDATE" snapshot --project "$TMP_PROJ" --format text >/dev/null
printf '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke","version":"1.0"}}}\n' \
  | "$CANDIDATE" stdio --profile fast --no-telemetry "$TMP_PROJ" | grep -q '"serverInfo"'
SWARM_GATE_BOARD_DIR="$TMP_PROJ/board" "$CANDIDATE" cli --project "$TMP_PROJ" board '{"action":"status"}' >/dev/null

echo "[5/5] Atomic swap -> $INSTALL_PATH"
mkdir -p "$(dirname "$INSTALL_PATH")"
if [ -f "$INSTALL_PATH" ]; then
  cp -f "$INSTALL_PATH" "${INSTALL_PATH}.prev"
fi
cp -f "$CANDIDATE" "${INSTALL_PATH}.tmp"
chmod 755 "${INSTALL_PATH}.tmp"
mv -f "${INSTALL_PATH}.tmp" "$INSTALL_PATH"

echo "DONE: swapped $CANDIDATE -> $INSTALL_PATH (backup: ${INSTALL_PATH}.prev)."
