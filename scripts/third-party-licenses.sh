#!/bin/bash
# Writes the license texts of all third-party code inside gotong-server to stdout.
# MIT, BSD, ISC and Apache-2.0 ask us to give their copyright notice and license text
# with every copy we share, so scripts/release.sh puts this in each release as
# THIRD_PARTY_LICENSES.txt.
#
# It covers:
#   - Go: every module compiled into gotong-server for macOS and Linux (Intel and ARM),
#     with the license files found in each package's folder and its parent folders
#     (some modules carry copied code with its own license in a sub-folder);
#   - the Go standard library;
#   - npm: the packages in frontend/ that go into the web app (not the build tools).
#   - the Plus Jakarta Sans font files in frontend/public/fonts.
# It stops with an error when a Go module or npm package has no license text, so
# someone looks at it before the release.
#
# Usage: bash scripts/third-party-licenses.sh > THIRD_PARTY_LICENSES.txt
#        (from the repo root, after scripts/build-web.sh, which installs frontend/)
set -euo pipefail
cd "$(dirname "$0")/.."

LICENSE_RE='^(LICEN[CS]E|COPYING|NOTICE|UNLICENSE)([._-].*)?$'
LINE='================================================================================'

if [ ! -d frontend/node_modules ]; then
  echo "third-party-licenses: run scripts/build-web.sh first (frontend/node_modules is missing)" >&2
  exit 1
fi

# One line per compiled package: module path, version, module folder, package folder.
# -e: keep going when the embedded web app is not built yet; we only need the list.
pkgs=$(for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go list -e -deps \
    -f '{{with .Module}}{{if not .Main}}{{.Path}}	{{.Version}}	{{.Dir}}	{{$.Dir}}{{end}}{{end}}' \
    ./cmd/gotong-server
done | sort -u)

cat <<EOF
Third-party licenses for Gotong Server

Gotong itself is under the Apache License 2.0 (see LICENSE and NOTICE in the repo).
gotong-server also contains the code below, from other people. Each part keeps its own
license, given here in full.

EOF

echo "$LINE"
echo "Go standard library ($(go env GOVERSION))"
echo "$LINE"
echo
cat "$(go env GOROOT)/LICENSE"
echo

echo "$LINE"
echo "Plus Jakarta Sans 6.0.2 (font files from @fontsource-variable/plus-jakarta-sans)"
echo "$LINE"
echo
cat frontend/public/fonts/OFL.txt
echo

missing=""
for mod in $(echo "$pkgs" | cut -f1 | sort -u); do
  rows=$(echo "$pkgs" | awk -F'\t' -v m="$mod" '$1 == m')
  version=$(echo "$rows" | head -1 | cut -f2)
  moddir=$(echo "$rows" | head -1 | cut -f3)
  # License files in each package folder and its parents, up to the module folder.
  files=$(echo "$rows" | cut -f4 | while read -r dir; do
    while :; do
      for f in "$dir"/*; do
        [ -f "$f" ] && basename "$f" | grep -qiE "$LICENSE_RE" && echo "$f"
      done
      [ "$dir" = "$moddir" ] || [ "$dir" = / ] && break
      dir=$(dirname "$dir")
    done
  done | sort -u)
  if [ -z "$files" ]; then
    missing="$missing $mod"
    continue
  fi
  echo "$LINE"
  echo "$mod $version"
  echo "$LINE"
  for f in $files; do
    echo
    echo "--- ${f#"$moddir"/} ---"
    echo
    cat "$f"
  done
  echo
done

# npm packages in the web app: production dependencies of frontend/, with their own
# dependencies. Packages with no license file get their source's license comment and,
# for MIT, the standard MIT text.
npm_out=$(cd frontend && { npm ls --omit=dev --all --parseable 2>/dev/null || true; } | tail -n +2 |
  node -e '
const fs = require("fs"), path = require("path");
const re = /^(licen[cs]e|copying|notice|unlicense)([._-].*)?$/i;
const MIT = `Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.`;
const LINE = "=".repeat(80);
const dirs = fs.readFileSync(0, "utf8").split("\n").filter(Boolean);
const pkgs = dirs.map((dir) => ({dir, pj: JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"))}))
  .sort((a, b) => a.pj.name.localeCompare(b.pj.name));
const missing = [];
let out = "";
for (const {dir, pj} of pkgs) {
  const files = fs.readdirSync(dir).filter((f) => re.test(f)).sort();
  let body = "";
  for (const f of files) body += `\n--- ${f} ---\n\n` + fs.readFileSync(path.join(dir, f), "utf8") + "\n";
  if (!files.length) {
    // The first comment block of the main file often holds the copyright line.
    const main = [pj.main, pj.module, "index.js"].filter(Boolean).map((m) => path.join(dir, m)).find((m) => fs.existsSync(m));
    const head = main ? (fs.readFileSync(main, "utf8").match(/^(\s*(\/\/.*|\/\*[\s\S]*?\*\/)\s*\n)+/) || [""])[0].trim() : "";
    const author = typeof pj.author === "string" ? pj.author : (pj.author && pj.author.name) || "";
    if (pj.license !== "MIT" && !/copyright/i.test(head)) { missing.push(pj.name); continue; }
    body = `\nLicense: ${pj.license}` + (pj.repository ? ` (source: ${pj.repository.url || pj.repository})` : "") + "\n";
    if (/copyright/i.test(head)) body += "\n--- notice from the source ---\n\n" + head + "\n";
    if (pj.license === "MIT") body += `\n--- MIT License ---\n\n` + (/copyright/i.test(head) ? "" : `Copyright (c) ${author}\n\n`) + MIT + "\n";
  }
  out += `${LINE}\nnpm: ${pj.name} ${pj.version}\n${LINE}\n${body}\n`;
}
process.stdout.write(out);
if (missing.length) { console.error("third-party-licenses: no license text for npm:", missing.join(" ")); process.exit(1); }
')
echo "$npm_out"

if [ -n "$missing" ]; then
  echo "third-party-licenses: no license file found for Go module(s):$missing" >&2
  exit 1
fi
