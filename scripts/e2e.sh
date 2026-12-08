#!/bin/bash
# UI tests (Playwright): the web app as an iPhone (WebKit, touch) and on a
# desktop (Chromium), against a throwaway gotong-server with a fake model.
# Needs Go, Node.js and about 300 MB for the two browsers (downloaded once).
set -e
cd "$(dirname "$0")/../e2e"
npm ci --no-audit --no-fund --silent
npx playwright install webkit chromium >/dev/null
npx playwright test "$@"
