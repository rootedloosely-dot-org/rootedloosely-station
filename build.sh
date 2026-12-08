#!/bin/sh
# Compile src/*.ts to web/*.js (embedded by the Go server) and vendor the piggy token sheet.
# Both outputs are committed; `./build.sh --check` fails if they are stale.
set -eu
cd "$(dirname "$0")"
TSC=${TSC:-$(command -v tsc || true)}
for c in /opt/homebrew/lib/node_modules/typescript/bin/tsc /usr/local/lib/node_modules/typescript/bin/tsc; do
  [ -f "$c" ] && TSC="node $c" && break
done
[ -n "$TSC" ] || { echo "build: ERROR no TypeScript compiler found" >&2; exit 2; }
# The token sheet is vendored from the main repository. In this standalone copy
# there is no upstream checkout, so the committed copy is canonical and the
# comparison is skipped; the site's build still checks it upstream.
upstream_tokens=../../internal/site/web/piggy/tokens.css
if [ "${1:-}" = "--check" ]; then
  out=$(mktemp -d)
  $TSC -p . --outDir "$out"
  for f in api compare i18n main md timer; do
    cmp -s "$out/$f.js" "web/$f.js" || { echo "build: web/$f.js is stale; run ./build.sh" >&2; exit 1; }
  done
  if [ -f "$upstream_tokens" ]; then
    cmp -s "$upstream_tokens" web/piggy/tokens.css || { echo "build: web/piggy/tokens.css differs from the site's" >&2; exit 1; }
  fi
  rm -rf "$out"
  exit 0
fi
$TSC -p .
if [ -f "$upstream_tokens" ]; then
  cp "$upstream_tokens" web/piggy/tokens.css
fi
