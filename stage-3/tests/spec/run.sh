#!/bin/sh
# Build stage-1 as committed (default HEAD), start it under the limits of spec §2, run the checks.
# Usage: run.sh [commit] [pytest arguments]
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(git -C "$here" rev-parse --show-toplevel)
stage=$(basename "$(dirname "$(dirname "$here")")")
commit=${1:-HEAD}; [ $# -gt 0 ] && shift
python=${PYTHON:-/Users/nathanchung/Projects/dark-factory/starfield-buildathon-2026/.venv/bin/python}
port=${PORT:-8103}; name=spec-tester-$stage
source=$(mktemp -d); trap 'rm -rf "$source"' EXIT
git -C "$repo" archive "$commit" "$stage" | tar -x -C "$source"
docker build -q -t "$name" "$source/$stage" >/dev/null
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --cpus 2 --memory 3g -e PORT="$port" -p "127.0.0.1:$port:$port" "$name" >/dev/null
echo "$stage at $(git -C "$repo" rev-parse --short "$commit")"
BASE_URL=http://127.0.0.1:$port CONTAINER=$name "$python" -m pytest -q "$here" "$@"
