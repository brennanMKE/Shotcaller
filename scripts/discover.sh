#!/bin/sh
# Finds Earshot and Mouthpiece on this network and prints a config.json for
# Shotcaller. With a file name it writes the file, but never over another one.
#
#   scripts/discover.sh [config.json]
set -eu
case $# in 0 | 1) ;; *) echo "usage: scripts/discover.sh [config.json]" >&2; exit 2 ;; esac
file=
if [ $# = 1 ]; then
  case $1 in /*) file=$1 ;; *) file=$PWD/$1 ;; esac
  [ ! -e "$file" ] || { echo "$file is there already, and stays as it is" >&2; exit 1; }
fi
cd "$(dirname "$0")/.."
found=$(go run ./cmd/shotcaller-discover)
if [ -z "$file" ]; then
  printf '%s\n' "$found"
else
  umask 077
  set -C # not over a file that was made meanwhile
  printf '%s\n' "$found" > "$file"
  echo "Wrote $file" >&2
fi
