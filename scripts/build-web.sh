#!/bin/bash
# Builds the web app (phone / browser UI) into core/webui/ui/dist, where
# gotong-server embeds it. Run before building gotong-server.
set -e
cd "$(dirname "$0")/../frontend"
[ -d node_modules ] || npm install --no-audit --no-fund
npm run build:web
