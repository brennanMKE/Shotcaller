#!/bin/sh
# Tests the page in the real web view, with a scripted user and without real
# servers, agents, sound or a microphone. scripts/ui/user.js replaces the calls
# to Go that need them. Needs a desktop session, but it may be locked.
set -eu
cd "$(dirname "$0")/.."
dir=$(mktemp -d)
# Git Bash on Windows: a path that other programs understand.
if command -v cygpath >/dev/null; then dir=$(cygpath -m "$dir"); fi
trap 'rm -rf "$dir"' EXIT
node scripts/ui/overlay.mjs "$dir"
go build -overlay "$dir/overlay.json" -o "$dir/shotcaller$(go env GOEXE)" . 2>"$dir/build.log" || { cat "$dir/build.log"; exit 1; }
# The developer window asks Go itself, so give it addresses where nothing answers.
# The colors are for the first paint: the page gets them in its HTML.
echo '{"earshot":{"urls":["http://127.0.0.1:1"]},"mouthpiece":{"urls":["http://127.0.0.1:1"]},"theme":"plum","appearance":"dark"}' >"$dir/config.json"
"$dir/shotcaller$(go env GOEXE)" --config "$dir/config.json" --check "$dir/report.json" >"$dir/app.log" 2>&1 || true
if ! node scripts/ui/report.mjs "$dir/report.json"; then
  grep -E 'ERR|panic|error' "$dir/app.log" || true
  exit 1
fi
