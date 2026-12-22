#!/bin/bash
# Gotong Server installer for macOS and Linux.
#
#   bash install.sh                 install, or update to the latest release
#   bash install.sh uninstall       stop and remove the server (keeps your data)
#   bash install.sh status          is it running?
#   bash install.sh restore <file>  stop the server, load a backup made with
#                                   'gotong-server export', start it again
#
# Options:
#   --from-source        build from the source code instead of downloading
#                        (needs git, Go and Node.js)
#   --binary <file>      install this gotong-server file (tests, offline)
#   --version <tag>      a specific release, e.g. v0.7.0 (default: latest)
#   --port <n>           API port (default 8787); the setup page uses port+1
#   --name <name>        a second, separate server (tests): own service,
#                        data folder and ports
#   --no-tailscale       do not share the server in your tailnet
#   --no-open            do not open the setup page at the end
#   --no-pair            on a new install, do not show a pairing code at the end
#   --restore <file>     new install: load this backup before the first start
#                        (moving a server to this machine)
#   --force              with restore: replace data and folders that are
#                        already here (they are kept aside first)
#
# The server runs in the background (launchd on macOS, systemd on Linux),
# starts by itself after a restart, and restarts if it stops. A new install
# ends with the server's address and a pairing code: connect the Gotong app
# with them, and the app asks for the OpenRouter key. More codes, keys and
# devices are on the setup page: gotong-server setup.
set -euo pipefail

REPO="aslamabdurrohim/gotong"
CMD="install"; FROM_SOURCE=""; BINARY=""; VERSION="latest"; PORT=8787; NAME=""
TAILSCALE=1; OPEN=1; PAIR=1; RESTORE=""; FORCE=""
while [ $# -gt 0 ]; do
  case "$1" in
    install|update|uninstall|status) CMD="$1" ;;
    restore) CMD="restore"; RESTORE="${2:-}"; [ $# -gt 1 ] && shift ;;
    --restore) RESTORE="$2"; shift ;;
    --force) FORCE=1 ;;
    --from-source) FROM_SOURCE=1 ;;
    --binary) BINARY="$2"; shift ;;
    --version) VERSION="$2"; shift ;;
    --port) PORT="$2"; shift ;;
    --name) NAME="$2"; shift ;;
    --no-tailscale) TAILSCALE="" ;;
    --no-open) OPEN="" ;;
    --no-pair) PAIR="" ;;
    -h|--help) sed -n '2,27p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Unknown option: $1 (see --help)" >&2; exit 2 ;;
  esac
  shift
done
ADMIN_PORT=$((PORT + 1))
say()  { printf '\033[1m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[31merror:\033[0m %s\n' "$*" >&2; exit 1; }
[ -n "$NAME" ] && { [[ "$NAME" =~ ^[a-z0-9-]{1,20}$ ]] || die "--name: lower-case letters, digits and - only"; }

OS=$(uname -s); ARCH=$(uname -m)
case "$OS" in Darwin) OS=darwin ;; Linux) OS=linux ;; *) die "Gotong Server runs on macOS and Linux only (this is $OS)." ;; esac
case "$ARCH" in x86_64|amd64) ARCH=amd64 ;; arm64|aarch64) ARCH=arm64 ;; *) die "Unsupported CPU: $ARCH" ;; esac
SUFFIX=${NAME:+-$NAME}

# ---- where things go ----
if [ "$OS" = darwin ]; then
  ROOT="$HOME/.gotong$SUFFIX"                         # program files
  DATA="$HOME/Library/Application Support/Gotong Server${NAME:+ $NAME}"
  LABEL="com.gotong.server$SUFFIX"
  PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
  BIN_REAL="$ROOT/lib/gotong-server"
  BIN="$ROOT/bin/gotong-server"                       # wrapper: knows the data folder
  SUDO=""
else
  [ "$(id -u)" = 0 ] && SUDO="" || SUDO="sudo"
  command -v systemctl >/dev/null || die "This installer needs systemd."
  ROOT="/opt/gotong$SUFFIX"
  DATA="/var/lib/gotong$SUFFIX"
  UNIT="gotong$SUFFIX"
  BIN_REAL="$ROOT/gotong-server"
  BIN="/usr/local/bin/gotong-server$SUFFIX"
  SVC_USER="gotong"
fi

# ---- service control ----
svc_stop() {
  if [ "$OS" = darwin ]; then
    launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
  else
    $SUDO systemctl disable --now "$UNIT" 2>/dev/null || true
  fi
}
svc_start() {
  if [ "$OS" = darwin ]; then
    launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
    # bootout finishes in the background. A running server first finishes
    # the agent replies in progress (up to an hour), so wait for it.
    for i in $(seq 1 3800); do
      launchctl bootstrap "gui/$(id -u)" "$PLIST" 2>/dev/null && return 0
      [ $((i % 30)) = 10 ] && echo "   waiting for the server to stop: it finishes the agent replies in progress first…"
      sleep 1
    done
    launchctl bootstrap "gui/$(id -u)" "$PLIST"
  else
    $SUDO systemctl daemon-reload
    $SUDO systemctl enable "$UNIT" >/dev/null 2>&1
    systemctl is-active --quiet "$UNIT" 2>/dev/null && echo "   restarting: a running server first finishes the agent replies in progress…"
    $SUDO systemctl restart "$UNIT"
  fi
}
healthy() { curl -fsS -m 2 "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; }

status() {
  if healthy; then
    say "Gotong Server is running: $(curl -fsS -m 2 "http://127.0.0.1:$PORT/healthz")"
  else
    say "Gotong Server is not answering on port $PORT."
  fi
  if [ "$OS" = darwin ]; then
    echo "   service: $LABEL ($( [ -f "$PLIST" ] && echo installed || echo not installed))"
    echo "   log:     $DATA/server.log"
  else
    echo "   service: $UNIT ($(systemctl is-active "$UNIT" 2>/dev/null || true)); log: journalctl -u $UNIT"
  fi
  echo "   data:    $DATA"
}

uninstall() {
  say "Stopping and removing Gotong Server${NAME:+ ($NAME)}"
  svc_stop
  if [ "$OS" = darwin ]; then
    rm -f "$PLIST"; rm -rf "$ROOT"
  else
    $SUDO rm -f "/etc/systemd/system/$UNIT.service" "$BIN"; $SUDO rm -rf "$ROOT"; $SUDO systemctl daemon-reload
  fi
  say "Removed. Your chats, agents and keys are still in: $DATA"
  echo "   Delete that folder yourself if you don't need them any more."
  if [ -n "$TAILSCALE" ] && command -v tailscale >/dev/null 2>&1; then
    echo "   If you shared it in your tailnet, stop that with: tailscale serve --https=443 off"
  fi
}

# ---- getting the program ----
sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

fetch_release() { # $1 = folder to put gotong-server in
  local asset="gotong-server-$OS-$ARCH" dir="$1" base
  if [ "$VERSION" = latest ]; then base="https://github.com/$REPO/releases/latest/download"
  else base="https://github.com/$REPO/releases/download/$VERSION"; fi
  say "Downloading $asset ($VERSION)"
  if curl -fsSL -o "$dir/$asset" "$base/$asset" 2>/dev/null && curl -fsSL -o "$dir/SHA256SUMS" "$base/SHA256SUMS" 2>/dev/null; then
    :
  elif command -v gh >/dev/null 2>&1; then
    # A private repository: download with your GitHub login.
    if [ "$VERSION" = latest ]; then
      gh release download -R "$REPO" -p "$asset" -p SHA256SUMS -D "$dir" --clobber
    else
      gh release download "$VERSION" -R "$REPO" -p "$asset" -p SHA256SUMS -D "$dir" --clobber
    fi || die "Download failed. Check 'gh auth status', or use --from-source."
  else
    die "Download failed. If the repository is private, install the GitHub CLI (gh) and run 'gh auth login', or use --from-source."
  fi
  local want got
  want=$(grep " $asset\$" "$dir/SHA256SUMS" | cut -d' ' -f1)
  got=$(sha256 "$dir/$asset")
  [ -n "$want" ] && [ "$want" = "$got" ] || die "Checksum mismatch for $asset: the download is damaged or was changed. Nothing was installed."
  say "Checksum OK"
  mv "$dir/$asset" "$dir/gotong-server"
}

build_source() { # $1 = folder
  for t in git go npm; do command -v $t >/dev/null || die "--from-source needs $t"; done
  say "Building from source (this takes a minute)"
  local src="$1/src"
  if [ "$VERSION" = latest ]; then git clone -q --depth 1 "https://github.com/$REPO.git" "$src"
  else git clone -q --depth 1 --branch "$VERSION" "https://github.com/$REPO.git" "$src"; fi
  (cd "$src" && bash scripts/build-web.sh >/dev/null && CGO_ENABLED=0 go build -trimpath \
     -ldflags "-s -w -X main.Version=$(git describe --tags --always)" -o "$1/gotong-server" ./cmd/gotong-server)
}

local_timezone() {
  if [ "$OS" = linux ] && command -v timedatectl >/dev/null; then timedatectl show -p Timezone --value 2>/dev/null && return; fi
  readlink /etc/localtime 2>/dev/null | sed 's#.*/zoneinfo/##' || true
}

# service_path is the PATH for the background service: the folders of the
# PATH this script runs with (so npx, uvx, node… that MCP servers need are
# found, also when installed with nvm or in ~/.local/bin), then the usual
# system folders. Only existing absolute folders; XML special characters
# are left out.
service_path() {
  local out="" d IFS=:
  for d in $PATH /opt/homebrew/bin /usr/local/bin /usr/bin /bin /usr/sbin /sbin; do
    case "$d" in /*) ;; *) continue ;; esac
    case "$d" in *'&'*|*'<'*|*'>'*) continue ;; esac
    [ -d "$d" ] || continue
    case ":$out:" in *":$d:"*) continue ;; esac
    out="${out:+$out:}$d"
  done
  printf '%s' "$out"
}

tailscale_bin() {
  command -v tailscale 2>/dev/null && return
  [ -x /Applications/Tailscale.app/Contents/MacOS/Tailscale ] && echo /Applications/Tailscale.app/Contents/MacOS/Tailscale
}

WORK=""
trap '[ -n "$WORK" ] && rm -rf "$WORK"' EXIT

install() {
  WORK=$(mktemp -d); local tmp="$WORK"
  if [ -n "$BINARY" ]; then cp "$BINARY" "$tmp/gotong-server"
  elif [ -n "$FROM_SOURCE" ]; then build_source "$tmp"
  else fetch_release "$tmp"; fi
  chmod 755 "$tmp/gotong-server"
  "$tmp/gotong-server" version >/dev/null 2>&1 || die "The downloaded program does not run on this machine."
  local ver; ver=$("$tmp/gotong-server" version)
  local tz; tz=$(local_timezone); tz=${tz:-UTC}
  local updating=""
  if healthy; then
    if { [ "$OS" = darwin ] && [ -f "$PLIST" ]; } || { [ "$OS" = linux ] && [ -f "/etc/systemd/system/$UNIT.service" ]; }; then
      updating=1
    else
      die "Something else is already using port $PORT (another Gotong server?). Stop it first, or use --port."
    fi
  fi

  if [ "$OS" = darwin ]; then
    mkdir -p "$ROOT/bin" "$ROOT/lib" "$DATA" "$HOME/Library/LaunchAgents"
    chmod 700 "$DATA"
    mv -f "$tmp/gotong-server" "$BIN_REAL"
    cat > "$BIN" <<EOF
#!/bin/sh
# Gotong Server command (installed by install.sh). Uses the server's data folder.
export GOTONG_HOME="\${GOTONG_HOME:-$DATA}"
exec "$BIN_REAL" "\$@"
EOF
    chmod 755 "$BIN"
    # caffeinate -s: the Mac does not go to sleep while on power, so agents
    # and phones can reach it (on battery it sleeps as usual).
    cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key><string>$LABEL</string>
    <key>ProgramArguments</key>
    <array>
        <string>/usr/bin/caffeinate</string><string>-s</string>
        <string>$BIN_REAL</string>
        <string>-addr</string><string>127.0.0.1:$PORT</string>
        <string>-admin-addr</string><string>127.0.0.1:$ADMIN_PORT</string>
    </array>
    <key>EnvironmentVariables</key>
    <dict>
        <key>GOTONG_HOME</key><string>$DATA</string>
        <key>TZ</key><string>$tz</string>
        <key>PATH</key><string>$(service_path)</string>
    </dict>
    <key>RunAtLoad</key><true/>
    <key>KeepAlive</key><true/>
    <key>ThrottleInterval</key><integer>10</integer>
    <key>ExitTimeOut</key><integer>3720</integer>
    <key>StandardOutPath</key><string>$DATA/server.log</string>
    <key>StandardErrorPath</key><string>$DATA/server.log</string>
</dict>
</plist>
EOF
  else
    id "$SVC_USER" >/dev/null 2>&1 || $SUDO useradd --system --home "$DATA" --shell /usr/sbin/nologin "$SVC_USER"
    $SUDO mkdir -p "$ROOT" "$DATA"
    $SUDO chown "$SVC_USER:$SVC_USER" "$DATA"; $SUDO chmod 700 "$DATA"
    $SUDO install -m 755 "$tmp/gotong-server" "$BIN_REAL"
    $SUDO tee "$BIN" >/dev/null <<EOF
#!/bin/sh
# Gotong Server command (installed by install.sh). Runs as the $SVC_USER user
# with the server's data folder.
export GOTONG_HOME="\${GOTONG_HOME:-$DATA}"
if [ "\$(id -un)" = "$SVC_USER" ]; then exec "$BIN_REAL" "\$@"; fi
exec sudo -u $SVC_USER GOTONG_HOME="\$GOTONG_HOME" "$BIN_REAL" "\$@"
EOF
    $SUDO chmod 755 "$BIN"
    $SUDO tee "/etc/systemd/system/$UNIT.service" >/dev/null <<EOF
[Unit]
Description=Gotong Server (AI agents)
Wants=network-online.target
After=network-online.target

[Service]
User=$SVC_USER
Group=$SVC_USER
Environment=GOTONG_HOME=$DATA
Environment=TZ=$tz
ExecStart=$BIN_REAL -addr 127.0.0.1:$PORT -admin-addr 127.0.0.1:$ADMIN_PORT
Restart=always
RestartSec=5
# A stop waits for agent replies in progress (up to 60 minutes, then it
# stops them itself): give it a little longer, and send the stop signal
# only to the server, not to the MCP servers and jobs it runs.
TimeoutStopSec=62min
KillMode=mixed
NoNewPrivileges=true
ProtectSystem=full
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF
  fi

  if [ -n "$RESTORE" ]; then
    [ -z "$updating" ] || die "--restore is for a new install; this server already runs. Use: bash install.sh restore <file>"
    run_restore
  fi
  if [ -n "$updating" ]; then say "Updating to Gotong Server $ver"; else say "Starting Gotong Server $ver"; fi
  svc_start
  for _ in $(seq 1 50); do healthy && break; sleep 0.3; done
  healthy || die "The server did not start. Look at the log: $( [ "$OS" = darwin ] && echo "$DATA/server.log" || echo "journalctl -u $UNIT")"
  say "Running on this computer at http://127.0.0.1:$PORT (time zone $tz)"
  local address="http://127.0.0.1:$PORT"

  if [ -n "$TAILSCALE" ] && [ -z "$NAME" ]; then
    local ts; ts=$(tailscale_bin || true)
    if [ -n "$ts" ] && "$ts" status >/dev/null 2>&1; then
      # On Linux "tailscale serve" needs root (or a Tailscale operator).
      if $SUDO "$ts" serve --bg "$PORT" >/dev/null 2>&1; then
        local dns; dns=$("$ts" status --json 2>/dev/null | sed -n 's/.*"DNSName": *"\([^"]*\)\.".*/\1/p' | head -1)
        say "Shared in your tailnet: https://$dns"
        [ -n "$dns" ] && address="https://$dns"
      else
        warn "Could not share over Tailscale (turn on HTTPS certificates in the Tailscale admin console → DNS, then use the button on the setup page)."
      fi
    else
      echo "   Tailscale is not running here; to reach the server from your phone, install Tailscale and use the setup page."
    fi
  fi

  echo
  # A new server: connect the first app right away; it then asks for the key.
  # The code is shown only in a terminal, so it never lands in a log file.
  if [ -z "$updating" ] && [ -z "$RESTORE" ] && [ -n "$PAIR" ] && [ -t 1 ]; then
    say "Next: connect the Gotong app (desktop app, or the web app in a browser)"
    echo "   Address:  $address"
    "$BIN" pair 2>&1 | sed 's/^/   /' || warn "Could not make a pairing code; make one on the setup page."
    echo "   If the server has no OpenRouter key yet, the app asks for it (or a local models address)."
    echo
    say "The setup page has more pairing codes, the keys and your devices"
  else
    say "Next: connect your devices and set the keys on the setup page"
  fi
  echo "   $BIN setup"
  [ -n "$OPEN" ] && "$BIN" setup >/dev/null 2>&1 && echo "   (opened in your browser)" || true
  if [ "$OS" = darwin ] && ! echo ":$PATH:" | grep -q ":$ROOT/bin:"; then
    echo "   To type just 'gotong-server', add this line to ~/.zprofile:  export PATH=\"$ROOT/bin:\$PATH\""
  fi
}

# run_restore loads $RESTORE into the (stopped) server's data folder.
run_restore() {
  [ -f "$RESTORE" ] || die "No backup file at $RESTORE"
  local file="$RESTORE"
  if [ "$OS" = linux ]; then # a copy only the service user can read (it has your chats)
    file=$($SUDO mktemp /tmp/gotong-restore.XXXXXX)
    $SUDO install -m 600 -o "$SVC_USER" -g "$SVC_USER" "$RESTORE" "$file"
  fi
  say "Loading the backup $RESTORE"
  "$BIN" restore ${FORCE:+-force} "$file" || { [ "$file" != "$RESTORE" ] && $SUDO rm -f "$file"; die "Restore failed (nothing was started)."; }
  [ "$file" != "$RESTORE" ] && $SUDO rm -f "$file"
  true
}

restore_cmd() {
  [ -n "$RESTORE" ] || die "Usage: bash install.sh restore <backup file>"
  [ -x "$BIN" ] || die "Gotong Server is not installed here. To move a server to this machine: bash install.sh --restore <file>"
  say "Stopping the server"
  svc_stop
  for _ in $(seq 1 30); do healthy || break; sleep 0.3; done
  run_restore
  say "Starting the server"
  svc_start
  for _ in $(seq 1 50); do healthy && break; sleep 0.3; done
  healthy || die "The server did not start. Look at the log: $( [ "$OS" = darwin ] && echo "$DATA/server.log" || echo "journalctl -u $UNIT")"
  say "Running on this computer at http://127.0.0.1:$PORT"
  echo "   Next: $BIN setup  (keys and devices)"
}

case "$CMD" in
  install|update) install ;;
  restore) restore_cmd ;;
  uninstall) uninstall ;;
  status) status ;;
esac
