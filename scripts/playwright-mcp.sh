#!/usr/bin/env bash
# Starts the Playwright MCP server (https://playwright.dev/docs/getting-started-mcp)
# for AI coding agents; .mcp.json points here. It runs:
# - headless, so no window opens on your screen;
# - isolated: a fresh browser profile each time, no saved logins;
# - with Google Chrome when it is installed, else Playwright's Chromium;
# - without Chrome's sandbox only when running as root (cloud containers),
#   because Chrome refuses to start as root with it.
# Its snapshots and logs go to a temp folder, not into the repo.
set -euo pipefail
args=(--headless --isolated --output-dir "${TMPDIR:-/tmp}/gotong-playwright-mcp")
if [ -x /opt/google/chrome/chrome ] || [ -d "/Applications/Google Chrome.app" ]; then
  args+=(--browser=chrome)
else
  args+=(--browser=chromium)
fi
if [ "$(id -u)" = 0 ]; then
  args+=(--no-sandbox)
fi
exec npx -y @playwright/mcp@0.0.88 "${args[@]}" "$@"
