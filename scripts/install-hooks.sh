#!/usr/bin/env bash
# Turns on the repo's git hooks (secret check before each commit) for this clone.
cd "$(git rev-parse --show-toplevel)" && git config core.hooksPath scripts/git-hooks && chmod +x scripts/git-hooks/* &&
  echo "Git hooks on: commits are checked for secrets and plain @mentions."
