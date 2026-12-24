#!/bin/sh
# Copies Earshot's turn detection into frontend/earshot at one commit.
# Usage: scripts/update-earshot.sh <Earshot checkout> [commit]
set -eu
from=$1
commit=$(git -C "$from" rev-parse --verify "${2:-HEAD}^{commit}")
cd "$(dirname "$0")/.."
to=frontend/earshot
for file in segmenter.mjs queue.mjs controller.mjs; do
  git -C "$from" show "$commit:internal/earshot/ui/$file" >"$to/$file.new" || { rm -f "$to"/*.new; exit 1; }
done
for file in "$to"/*.new; do mv "$file" "${file%.new}"; done
cat >"$to/README.md" <<EOF
These modules come from [Earshot](https://github.com/brennanMKE/Earshot), commit
\`$commit\`. Don't change them here: change them there, and run
\`scripts/update-earshot.sh\`. Their own tests are in Earshot too.
EOF
node --test frontend/*.test.mjs
