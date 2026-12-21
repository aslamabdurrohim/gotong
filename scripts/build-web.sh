#!/bin/bash
# Builds the web app (phone / browser UI) into core/webui/ui/dist, where
# gotong-server embeds it. Run before building gotong-server.
set -e
cd "$(dirname "$0")/../frontend"
npm install --no-audit --no-fund --silent   # also picks up a new package on an old checkout
npm run build:web
