#!/usr/bin/env bash
set -euo pipefail

# One-shot migration from legacy ~/.config/mcp-gate -> ~/.config/swarm-gate.
# Does not delete the old directory (safe to inspect and remove manually after verifying).

OLD_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/mcp-gate"
NEW_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/swarm-gate"

if [ ! -d "$OLD_DIR" ]; then
  echo "Nothing to migrate: $OLD_DIR does not exist."
  exit 0
fi

if [ -d "$NEW_DIR" ] && [ "${FORCE:-0}" != "1" ]; then
  echo "Destination $NEW_DIR already exists. Re-run with FORCE=1 to merge."
  exit 1
fi

mkdir -p "$NEW_DIR"
chmod 700 "$NEW_DIR"

cp -an "$OLD_DIR/." "$NEW_DIR/"

# Rename daemon log/pid filenames if present.
[ -f "$NEW_DIR/mcp-gate.log" ] && [ ! -f "$NEW_DIR/swarm-gate.log" ] && mv "$NEW_DIR/mcp-gate.log" "$NEW_DIR/swarm-gate.log"
[ -f "$NEW_DIR/mcp-gate.pid" ] && [ ! -f "$NEW_DIR/swarm-gate.pid" ] && mv "$NEW_DIR/mcp-gate.pid" "$NEW_DIR/swarm-gate.pid"

# Enforce strict permissions on sensitive files.
for f in token config.json oauth-store.json agent_links.json; do
  [ -f "$NEW_DIR/$f" ] && chmod 600 "$NEW_DIR/$f"
done
if [ -d "$NEW_DIR/cookies" ]; then
  chmod 700 "$NEW_DIR/cookies"
  find "$NEW_DIR/cookies" -type f -exec chmod 600 {} +
fi

echo "Migrated $OLD_DIR -> $NEW_DIR (old directory preserved as backup)."
echo "Next steps:"
echo "  1. Build & smoke-test candidate: scripts/swap-prod.sh"
echo "  2. Stop old mcp-gate daemon and start swarm-gate."
echo "  3. Re-run: swarm-gate init --host agy   # (or --host omp) to refresh adapters."
