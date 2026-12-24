#!/bin/sh
# Downloads the speech servers' programs that build/darwin/servers.txt names, and
# checks them. Usage: scripts/servers.sh <folder>
set -eu
to=$1
list=$(cd "$(dirname "$0")/.." && pwd)/build/darwin/servers.txt
mkdir -p "$to"
grep -v '^#' "$list" | while read -r name version hash; do
  file=$to/$name-$version
  if [ ! -e "$file" ]; then
    case $name in earshot) repo=Earshot ;; mouthpiece) repo=Mouthpiece ;; *) echo "unknown server $name" >&2; exit 1 ;; esac
    curl -fsSL -o "$file.new" "https://github.com/brennanMKE/$repo/releases/download/v$version/$name-macos-arm64"
    mv "$file.new" "$file"
  fi
  echo "$hash  $file" | shasum -a 256 -c - >/dev/null || { rm -f "$file"; echo "$name $version is not the pinned file" >&2; exit 1; }
  chmod 755 "$file"
  cp "$file" "$to/$name"
  echo "$name $version"
done
