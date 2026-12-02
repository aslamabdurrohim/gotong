#!/bin/sh
# Renders the phone web app icons (full-bleed, bigger hands) into
# frontend/public. Needs python3 and rsvg-convert (librsvg).
set -e
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
(cd "$tmp" && python3 "$OLDPWD/docs/icon-gen.py")
rsvg-convert -w 180 -h 180 "$tmp/phone-icon.svg" -o frontend/public/apple-touch-icon.png
rsvg-convert -w 192 -h 192 "$tmp/phone-icon.svg" -o frontend/public/icon-192.png
rsvg-convert -w 512 -h 512 "$tmp/phone-icon.svg" -o frontend/public/icon-512.png
rm -rf "$tmp"
echo "phone icons written to frontend/public"
