#!/bin/bash
# Checks the gotong-server binary end to end in a throwaway data folder:
# build (also for Linux and Windows), set-key, tokens, serve and HTTP calls.
# Usage: scripts/server-check.sh   (from the repo root)
set -u
FAIL=0
ok()   { echo "PASS  $1"; }
bad()  { echo "FAIL  $1"; FAIL=1; }
TMP=$(mktemp -d)
trap 'kill $PID 2>/dev/null; rm -rf "$TMP"' EXIT
PID=""
BIN="$TMP/gotong-server"

bash scripts/build-web.sh >/dev/null 2>&1 && ok "build web app" || bad "build web app"
go build -ldflags "-X main.Version=check" -o "$BIN" ./cmd/gotong-server && ok "build (this machine)" || { bad "build"; exit 1; }
for target in linux/amd64 linux/arm64 windows/amd64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -o "$TMP/x" ./cmd/gotong-server && ok "cross-build $target" || bad "cross-build $target"
done

export GOTONG_HOME="$TMP/home"
unset OPENROUTER_API_KEY
"$BIN" info | grep -q "api key:     missing" && ok "info: no key yet" || bad "info: no key yet"

# A fresh server starts without keys and waits; keys and devices are set up
# on the setup page (its own port, this computer only).
H2="$TMP/home2"; mkdir -p "$H2"
GOTONG_HOME="$H2" "$BIN" -addr 127.0.0.1:18797 -admin-addr 127.0.0.1:18798 >"$TMP/nokey.log" 2>&1 &
PID=$!
for i in $(seq 1 50); do curl -s http://127.0.0.1:18797/healthz >/dev/null && break; sleep 0.2; done
curl -s http://127.0.0.1:18797/healthz | grep -q '"ready":false' && grep -q "waiting for an OpenRouter key or a local models address" "$TMP/nokey.log" && ok "serve without key waits for it" || { bad "serve without key"; cat "$TMP/nokey.log"; }
GOTONG_HOME="$H2" "$BIN" -addr 127.0.0.1:18799 -admin-addr 0.0.0.0:18800 >/dev/null 2>&1 && bad "setup page refuses a non-local address" || ok "setup page refuses a non-local address"
ADM=$(cat "$H2/admin-token")
[ "$(stat -f %Lp "$H2/admin-token" 2>/dev/null || stat -c %a "$H2/admin-token")" = "600" ] && ok "admin-token is mode 600" || bad "admin-token mode"
acode() { curl -s -o "$TMP/abody" -w '%{http_code}' "$@"; }
[ "$(acode http://127.0.0.1:18798/)" = 403 ] && grep -q "gotong-server setup" "$TMP/abody" && ok "setup page needs the sign-in link" || bad "setup page signed out"
[ "$(acode -H "X-Admin-Token: $ADM" -H 'Host: evil.example:18798' http://127.0.0.1:18798/api/state)" = 403 ] && ok "setup page: wrong Host refused (DNS rebinding)" || bad "setup page Host check"
[ "$(acode -X POST -H "X-Admin-Token: $ADM" -H 'Origin: http://evil.example' -d '{}' http://127.0.0.1:18798/api/pair)" = 403 ] && ok "setup page: other website refused (Origin)" || bad "setup page Origin check"
[ "$(acode "http://127.0.0.1:18798/login?t=$ADM")" = 403 ] && ok "setup page: the admin token is not a sign-in link" || bad "token sign-in link"
[ "$(acode -H "X-Admin-Token: $ADM" http://127.0.0.1:18798/api/login-code)" = 405 ] && ok "setup page: actions need POST" || bad "setup page GET action"
LCODE=$(curl -s -X POST -H "X-Admin-Token: $ADM" http://127.0.0.1:18798/api/login-code | grep -o '"code":"[0-9a-f]*"' | cut -d'"' -f4)
[ "$(acode -c "$TMP/cj" "http://127.0.0.1:18798/login?c=$LCODE")" = 303 ] && [ "$(acode -b "$TMP/cj" http://127.0.0.1:18798/)" = 200 ] && grep -q "Gotong Server" "$TMP/abody" && ! grep -q "$ADM" "$TMP/cj" && ok "sign-in link opens the setup page (cookie is not the token)" || bad "setup page sign-in"
[ "$(acode "http://127.0.0.1:18798/login?c=$LCODE")" = 403 ] && ok "a sign-in link works once" || bad "sign-in link reuse"
[ "$(acode -b "$TMP/cj" -H 'Sec-Fetch-Site: same-site' http://127.0.0.1:18798/api/state)" = 403 ] && ok "setup page: other ports of this computer refused" || bad "setup page same-site"
SLINK=$(GOTONG_HOME="$H2" "$BIN" setup -print | grep -o 'http://[^ ]*')
echo "$SLINK" | grep -q "login?c=" && ! echo "$SLINK" | grep -q "$ADM" && ok "setup command prints a one-time sign-in link" || bad "setup command"
[ "$(acode -b "$TMP/cj" -X POST -d '{"key":"sk-or-v1-not-a-real-key"}' http://127.0.0.1:18798/api/openrouter)" = 200 ] && sleep 1 && curl -s http://127.0.0.1:18797/healthz | grep -q '"ready":true' && ok "OpenRouter key from the setup page starts the agents (no restart)" || { bad "key from setup page"; cat "$TMP/abody"; }
grep -q "sk-or-v1-not-a-real-key" "$TMP/nokey.log" && bad "key not in the log" || ok "key not in the log"
acode -b "$TMP/cj" http://127.0.0.1:18798/api/state >/dev/null; grep -q '"openRouter":true' "$TMP/abody" && ! grep -q "not-a-real-key" "$TMP/abody" && ok "setup page shows the key is set, never the key" || bad "setup page key status"
PAIROUT=$(GOTONG_HOME="$H2" "$BIN" pair laptop)
PAIR=$(echo "$PAIROUT" | grep '^Pairing code:' | grep -o '[A-Z0-9]\{4\}-[A-Z0-9]\{4\}')
[ -n "$PAIR" ] && ok "pair command makes a code" || bad "pair command"
echo "$PAIROUT" | grep -q "^Pairing link: http://127.0.0.1:18797/#pair=$PAIR\$" && ok "pair command shows the pairing link" || bad "pairing link"
pairbody() { printf '{"code":"%s","device":"%s"}' "$1" "$2"; } # (bash 3.2 mangles \" inside "$(...)")
[ "$(acode -X POST -d "$(pairbody WRONG-CODE x)" http://127.0.0.1:18797/v1/pair)" = 415 ] && ok "pairing without JSON → 415" || bad "pairing without JSON"
[ "$(acode -X POST -H 'Content-Type: application/json' -d "$(pairbody WRONG-CODE x)" http://127.0.0.1:18797/v1/pair)" = 401 ] && ok "wrong pairing code → 401" || bad "wrong pairing code"
[ "$(acode -X POST -H 'Content-Type: application/json' -d "$(pairbody "$PAIR" ignored)" http://127.0.0.1:18797/v1/pair)" = 200 ] && grep -q '"device":"laptop"' "$TMP/abody" && ok "pairing gives the device a token" || { bad "pairing"; cat "$TMP/abody"; }
PTOK=$(grep -o 'gts_[0-9a-f]*' "$TMP/abody")
[ "$(acode -X POST -H "Authorization: Bearer $PTOK" http://127.0.0.1:18797/v1/rpc/Status)" = 200 ] && ok "paired device can use the API" || bad "paired token"
[ "$(acode -X POST -H 'Content-Type: application/json' -d "$(pairbody "$PAIR" again)" http://127.0.0.1:18797/v1/pair)" = 401 ] && ok "a pairing code works once" || bad "pairing code reuse"
[ "$(acode -X POST -H "Authorization: Bearer $PTOK" -d '["x"]' http://127.0.0.1:18797/v1/rpc/SetOpenRouterKey)" = 404 ] && ok "SetOpenRouterKey hidden → 404" || bad "SetOpenRouterKey hidden"
[ "$(acode -b "$TMP/cj" -X POST -d '{"name":"laptop"}' http://127.0.0.1:18798/api/devices/revoke)" = 200 ] && [ "$(acode -X POST -H "Authorization: Bearer $PTOK" http://127.0.0.1:18797/v1/rpc/Status)" = 401 ] && ok "removing a device on the setup page signs it out" || bad "setup page revoke"
kill -TERM $PID; wait $PID 2>/dev/null; PID=""
echo "sk-or-v1-not-a-real-key" | "$BIN" set-key >/dev/null && "$BIN" info | grep -q "api key:     set" && ok "set-key from stdin" || bad "set-key"
[ "$(stat -f %Lp "$GOTONG_HOME/secrets.json" 2>/dev/null || stat -c %a "$GOTONG_HOME/secrets.json")" = "600" ] && ok "secrets.json is mode 600" || bad "secrets.json mode"
unset TAVILY_API_KEY
"$BIN" info | grep -q "web search:  off" && ok "info: web search off" || bad "info: web search off"
echo "tvly-not-a-real-key" | "$BIN" set-tavily-key >/dev/null && "$BIN" info | grep -q "web search:  on" && ok "set-tavily-key from stdin" || bad "set-tavily-key"
echo "" | "$BIN" set-tavily-key >/dev/null && "$BIN" info | grep -q "web search:  off" && ok "set-tavily-key with empty line removes it" || bad "set-tavily-key remove"

TOKEN=$("$BIN" token add mac | grep -o 'gts_[0-9a-f]*')
[ -n "$TOKEN" ] && ok "token add" || bad "token add"
"$BIN" token add mac >/dev/null 2>&1 && bad "duplicate device refused" || ok "duplicate device refused"
"$BIN" token add phone >/dev/null && "$BIN" token list | grep -q phone && ok "token list" || bad "token list"
grep -q "$TOKEN" "$GOTONG_HOME/devices.json" && bad "token stored in plain text" || ok "only the token hash is stored"

"$BIN" -addr 127.0.0.1:18787 -admin-addr 127.0.0.1:18788 >"$TMP/serve.log" 2>&1 &
PID=$!
for i in $(seq 1 50); do curl -s http://127.0.0.1:18787/healthz >/dev/null && break; sleep 0.2; done
curl -s http://127.0.0.1:18787/healthz | grep -q '"ready":true' && ok "serve + /healthz" || { bad "serve"; cat "$TMP/serve.log"; }
code() { curl -s -o "$TMP/body" -w '%{http_code}' "$@"; }
[ "$(code -X POST -H 'Authorization: Bearer gts_wrong' -d '["main"]' http://127.0.0.1:18787/v1/rpc/History)" = 401 ] && ok "wrong token → 401" || bad "wrong token"
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" -d '["main"]' http://127.0.0.1:18787/v1/rpc/History)" = 200 ] && ok "RPC History → 200" || { bad "RPC History"; cat "$TMP/body"; }
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" -d '["x"]' http://127.0.0.1:18787/v1/rpc/SetAPIKey)" = 404 ] && ok "SetAPIKey hidden → 404" || bad "SetAPIKey hidden"
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" -d '["x"]' http://127.0.0.1:18787/v1/rpc/SetTavilyKey)" = 404 ] && ok "SetTavilyKey hidden → 404" || bad "SetTavilyKey hidden"
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" http://127.0.0.1:18787/v1/rpc/WebStatus)" = 200 ] && grep -q '"hasKey":false' "$TMP/body" && ok "RPC WebStatus" || bad "RPC WebStatus"
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" http://127.0.0.1:18787/v1/rpc/Status)" = 200 ] && grep -q '"ready":true' "$TMP/body" && ok "RPC Status" || bad "RPC Status"
# A paired device can set the keys but never read them; changes are logged with the device's name.
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" http://127.0.0.1:18787/v1/rpc/Keys)" = 200 ] && grep -q '"openRouter":true' "$TMP/body" && grep -q '"tavily":false' "$TMP/body" && ok "RPC Keys says only whether keys are set" || { bad "RPC Keys"; cat "$TMP/body"; }
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" -d '["tvly-from-a-device"]' http://127.0.0.1:18787/v1/rpc/SaveTavilyKey)" = 200 ] && grep -q '"tavily":true' "$TMP/body" && ! grep -q "from-a-device" "$TMP/body" && ok "a device sets the Tavily key and never gets it back" || { bad "SaveTavilyKey"; cat "$TMP/body"; }
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" http://127.0.0.1:18787/v1/rpc/WebStatus)" = 200 ] && grep -q '"hasKey":true' "$TMP/body" && ok "web search is on at once" || bad "web search after SaveTavilyKey"
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" -d '["sk-or-v1-from-a-device"]' http://127.0.0.1:18787/v1/rpc/SaveOpenRouterKey)" = 200 ] && grep -q '"ready":true' "$TMP/body" && ! grep -q "from-a-device" "$TMP/body" && ok "a device replaces the OpenRouter key" || { bad "SaveOpenRouterKey"; cat "$TMP/body"; }
grep -q 'SaveTavilyKey from device "mac"' "$TMP/serve.log" && grep -q 'SaveOpenRouterKey from device "mac"' "$TMP/serve.log" && ! grep -q "from-a-device" "$TMP/serve.log" && ok "key changes logged with the device, never the key" || bad "key change log"
[ "$(code -X POST -H "Authorization: Bearer $TOKEN" -d '[""]' http://127.0.0.1:18787/v1/rpc/SaveTavilyKey)" = 200 ] && grep -q '"tavily":false' "$TMP/body" && ok "a device removes the Tavily key" || bad "remove Tavily key"
curl -s -N -m 2 -H "Authorization: Bearer $TOKEN" http://127.0.0.1:18787/v1/events | grep -q "server:hello" && ok "events stream" || bad "events stream"
[ "$(code -X OPTIONS http://127.0.0.1:18787/v1/rpc/Status)" = 204 ] && ! curl -s -D - -o /dev/null -X OPTIONS -H "Origin: https://example.com" http://127.0.0.1:18787/v1/rpc/Status | grep -qi "access-control-allow-origin" && ok "no CORS for other websites" || bad "CORS headers"
[ "$(code http://127.0.0.1:18787/)" = 200 ] && grep -q "<title>Gotong" "$TMP/body" && ok "web app at /" || bad "web app at /"
[ "$(code http://127.0.0.1:18787/manifest.webmanifest)" = 200 ] && grep -q standalone "$TMP/body" && ok "web app manifest" || bad "manifest"
[ "$(code http://127.0.0.1:18787/sw.js)" = 200 ] && ok "service worker file" || bad "sw.js"
curl -s http://127.0.0.1:18787/ | grep -o 'assets/index-[^"]*\.js' | head -1 > "$TMP/js"
[ -n "$(cat "$TMP/js")" ] && [ "$(code "http://127.0.0.1:18787/$(cat "$TMP/js")")" = 200 ] && ! grep -q "wailsio" "$TMP/body" && ok "web bundle has no desktop runtime" || bad "web bundle"
"$BIN" token revoke mac >/dev/null && [ "$(code -X POST -H "Authorization: Bearer $TOKEN" http://127.0.0.1:18787/v1/rpc/Status)" = 401 ] && ok "revoke → 401 at once" || bad "revoke"
sleep 1; ls "$GOTONG_HOME/backups"/gotong-*.db >/dev/null 2>&1 && ok "daily backup made at start" || bad "daily backup at start"
kill -TERM $PID; wait $PID 2>/dev/null; grep -q "stopped" "$TMP/serve.log" && ok "clean stop on SIGTERM" || bad "clean stop"
PID=""

# Graceful stop: a stop waits for an agent reply in progress (the fake model
# takes 5 s for "E2E slow"), starts no new one, and a second stop is at once.
if command -v node >/dev/null; then
  node e2e/fake-llm.mjs 18899 >"$TMP/fake.log" 2>&1 &
  FAKE=$!
  trap 'kill $PID $FAKE 2>/dev/null; rm -rf "$TMP"' EXIT
  TOKEN=$("$BIN" token add stopper | grep -o 'gts_[0-9a-f]*')
  rpc() { local m=$1; shift; curl -s -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d "$1" "http://127.0.0.1:18787/v1/rpc/$m"; }
  startsrv() {
    "$BIN" -addr 127.0.0.1:18787 -admin-addr 127.0.0.1:18788 >"$TMP/$1" 2>&1 &
    PID=$!
    for i in $(seq 1 50); do curl -s http://127.0.0.1:18787/healthz | grep -q '"ready":true' && break; sleep 0.2; done
  }
  for i in $(seq 1 50); do curl -s http://127.0.0.1:18899/v1/models >/dev/null && break; sleep 0.2; done
  startsrv stop1.log
  rpc SetLocalModels '["http://127.0.0.1:18899/v1"]' >/dev/null
  rpc SaveAgent '[{"id":"assistant","handle":"assistant","name":"Assistant","model":"local/fake","systemPrompt":"Help."},false]' >/dev/null
  OTHER=$(rpc CreateChannel '["stopcheck","assistant"]' | grep -o '"id":"[^"]*"' | head -1 | cut -d'"' -f4)
  rpc Send '["main","","E2E slow graceful"]' >/dev/null
  sleep 1
  kill -TERM $PID; sleep 1.5
  kill -0 $PID 2>/dev/null && grep -q "waiting for 1 agent reply" "$TMP/stop1.log" && ok "stop waits for the agent reply in progress" || { bad "graceful stop waits"; cat "$TMP/stop1.log"; }
  rpc Send "[\"$OTHER\",\"\",\"hello while stopping\"]" | grep -q '"agents":null\|"agents":\[\]' && ok "no new agent reply while stopping" || bad "new reply while stopping"
  for i in $(seq 1 50); do kill -0 $PID 2>/dev/null || break; sleep 0.2; done
  wait $PID 2>/dev/null
  grep -q "the agents finished their work" "$TMP/stop1.log" && grep -q "stopped" "$TMP/stop1.log" && ok "stops after the reply finished" || { bad "stop after the reply"; cat "$TMP/stop1.log"; }
  startsrv stop2.log
  rpc History '["main"]' | grep -q "slow job finished." && ok "the reply in progress was saved" || bad "reply saved after the stop"
  rpc History "[\"$OTHER\"]" | grep -q "Gotong is restarting" && ok "a message sent while stopping gets a notice" || bad "notice while stopping"
  rpc Send '["main","","E2E slow again"]' >/dev/null
  sleep 1
  kill -TERM $PID; sleep 0.5; kill -TERM $PID
  for i in $(seq 1 25); do kill -0 $PID 2>/dev/null || break; sleep 0.2; done
  ! kill -0 $PID 2>/dev/null && grep -q "stopping now" "$TMP/stop2.log" && ok "a second stop signal stops at once" || { bad "second stop"; cat "$TMP/stop2.log"; }
  wait $PID 2>/dev/null; PID=""
  kill $FAKE 2>/dev/null; wait $FAKE 2>/dev/null
  "$BIN" token revoke stopper >/dev/null # the -data check below counts devices
else
  echo "SKIP  graceful stop (needs node for the fake model)"
fi

"$BIN" backup -keep 2 >/dev/null && "$BIN" backup -keep 2 >/dev/null && "$BIN" backup -keep 2 >/dev/null
[ "$(ls "$GOTONG_HOME/backups"/gotong-*.db | wc -l | tr -d ' ')" = 2 ] && ok "backup command keeps the newest 2" || bad "backup keep"
unset GOTONG_HOME
"$BIN" -data "$TMP/home" info | grep -q "devices:     1" && ok "-data flag" || bad "-data flag"

[ $FAIL = 0 ] && echo "SERVER CHECK: ALL PASSED" || { echo "SERVER CHECK: FAILED"; exit 1; }
