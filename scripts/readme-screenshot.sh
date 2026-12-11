#!/bin/bash
# Remakes docs/screenshot.png for the README: a throwaway server with demo
# agents and a scripted model (no real chats, no keys, no cost).
# Needs Go and Node.js; uses the Playwright install of the UI tests.
set -e
cd "$(dirname "$0")/.."
bash scripts/build-web.sh >/dev/null
BIN="$(mktemp -d)/gotong-server"
go build -o "$BIN" ./cmd/gotong-server
(cd e2e && npm ci --no-audit --no-fund --silent && npx playwright install chromium >/dev/null && node demo/shoot.mjs "$BIN" "$PWD/../docs/screenshot.png")
