#!/usr/bin/env bash
# Opens or edits a pull request, after checking the title and body for plain
# @name mentions (scripts/check-mentions.sh). Use it instead of gh directly.
#   scripts/pr.sh create <head-branch> "<title>" body.md
#   scripts/pr.sh edit <number> body.md
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo="aslamabdurrohim/gotong"
case "${1:-}" in
  create)
    printf '%s\n' "$3" | "$here/check-mentions.sh"
    "$here/check-mentions.sh" "$4"
    gh api "repos/$repo/pulls" -f title="$3" -f head="$2" -f base=main -F body=@"$4" --jq '.number,.html_url' ;;
  edit)
    "$here/check-mentions.sh" "$3"
    gh api -X PATCH "repos/$repo/pulls/$2" -F body=@"$3" --jq '.number,.html_url' ;;
  *) echo "usage: scripts/pr.sh create <head> <title> <body.md> | edit <number> <body.md>" >&2; exit 2 ;;
esac
