#!/bin/bash
# UI tests (Playwright): the web app as an iPhone (WebKit, touch) and on a
# desktop (Chromium), against a throwaway gotong-server with a fake model.
# Needs Go, Node.js and about 300 MB for the two browsers (downloaded once).
set -e
# First the fast checks of pure frontend code (no browser, a second).
(cd "$(dirname "$0")/../frontend" && node --test)
cd "$(dirname "$0")/../e2e"
npm ci --no-audit --no-fund --silent
npx playwright install webkit chromium >/dev/null
npx playwright test "$@"
