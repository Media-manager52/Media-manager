#!/usr/bin/env bash
# Re-renders the Nuvio collection tiles into <addon data>/state/art (served by
# the addon at /<token>/art/). Run from anywhere; needs python3, node and a
# playwright install (PLAYWRIGHT_DIR, default ~/tools/pw).
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../../../.." && pwd)"
data="${STREMIO_DATA_HOST_PATH:-$repo/data/stremio}"
# PROFILE=kids renders the kids profile's "Børn" tiles into state-kids/art.
var=STREMIO_ADDON_TOKEN; state=state
if [ "${PROFILE:-main}" = kids ]; then var=STREMIO_KIDS_ADDON_TOKEN; state=state-kids; fi
token="$(grep -E "^$var=" "$repo/.env.stremio" | cut -d= -f2)"
addon="${ADDON_URL:-http://127.0.0.1:${STREMIO_ADDON_PORT:-28095}}/$token"
tmdb_token_file="${TMDB_TOKEN_FILE:-$repo/data/provider-secrets/tmdb_token}"
target="${ART_DIR:-$data/$state/art}"
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
python3 -I "$here/prepare.py" "$addon" "$tmdb_token_file" "$work/input.json"
NODE_PATH="${PLAYWRIGHT_DIR:-$HOME/tools/pw}/node_modules" node "$here/render.mjs" "$work/input.json" "$work/out"
mkdir -p "$target"
for f in "$work"/out/*; do install -m 0644 "$f" "$target/.$(basename "$f").new" && mv -f "$target/.$(basename "$f").new" "$target/$(basename "$f")"; done
echo "art updated in $target"
