#!/bin/sh
# Old name: all icons (phone, Mac, Windows, menu bar) now come from one script.
exec python3 "$(dirname "$0")/make-icons.py"
