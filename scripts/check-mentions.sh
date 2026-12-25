#!/usr/bin/env bash
# Refuses text with a plain @name: on GitHub that notifies a real account
# (agent handles like "assistant" or "dev" are real users). Put handles in
# backticks: `@assistant`. Code spans (`…`) and e-mail addresses are fine.
# Usage: scripts/check-mentions.sh FILE... (or text on stdin). Exit 1 = found.
perl -ne '
  next if /^\s*(Co-Authored-By|Claude-Session):/i;
  (my $l = $_) =~ s/`[^`]*`//g;           # drop code spans
  if ($l =~ /(?<![\w`@.\/])@[A-Za-z][\w-]*/) {
    print STDERR "plain mention on line $.: $_"; $bad = 1;
  }
  END { if ($bad) { print STDERR "Put handles in backticks, like `\@assistant`.\n"; exit 1 } }
' "$@"
