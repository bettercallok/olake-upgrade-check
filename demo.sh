#!/bin/sh
set -eu
cd "$(dirname "$0")"
if command -v go >/dev/null 2>&1; then
  tmp=$(mktemp -d)
  trap 'rm -f "$tmp/olake-upgrade-check"; rmdir "$tmp"' EXIT
  bin="$tmp/olake-upgrade-check"
  go build -o "$bin" .
else
  bin=./olake-upgrade-check
  if [ ! -x "$bin" ]; then
    echo "Install Go 1.22+ or place a built olake-upgrade-check executable here." >&2
    exit 2
  fi
fi
"$bin" --driver mysql --from v1.3.0 --to v1.3.1 \
  --state testdata/state.json --available-streams testdata/available_streams.json \
  --selected-streams testdata/selected_streams.json "$@"
