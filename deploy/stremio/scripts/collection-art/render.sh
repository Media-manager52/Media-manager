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
if [ "${PROFILE:-main}" = kids ]; then var=STREMIO_KIDS_ADDON_TOKEN; state="state-kids"; fi
# Empty when Media Manager made the shared address itself.
token="$(grep -sE "^$var=" "$repo/.env.stremio" | cut -d= -f2 || true)"
base="${ADDON_URL:-http://127.0.0.1:${STREMIO_ADDON_PORT:-28095}}"
# With the shared links turned off (Settings, Stremio) only personal viewer
# addresses answer. Then use the profile's viewer ART_VIEWER (default: the
# first viewer of the profile); catalog reads are not recorded as playback.
# Media Manager keeps the viewers in its database, so ask its API; the owner
# token goes through the environment, never the command line.
if [ -z "$token" ] || ! curl -fsS -o /dev/null --max-time 20 "$base/$token/manifest.json" 2>/dev/null; then
  env_value() { grep -sE "^$1=" "$repo/.env" | tail -n 1 | cut -d= -f2- || true; }
  api_port="$(env_value MEDIA_MANAGER_API_PORT)"
  token="$(OWNER_TOKEN="${OWNER_TOKEN:-$(env_value OWNER_TOKEN)}" python3 -I - "http://127.0.0.1:${api_port:-28081}" "${PROFILE:-main}" "${ART_VIEWER:-}" <<'PY'
import json, os, sys, urllib.request
api, profile, wanted = sys.argv[1:4]
request = urllib.request.Request(api + "/api/v1/settings/stremio/viewers", headers={"Authorization": "Bearer " + os.environ["OWNER_TOKEN"]})
try:
    with urllib.request.urlopen(request, timeout=30) as response:
        viewers = json.load(response)["data"]
except Exception as err:
    sys.exit(f"the shared address does not answer and Media Manager's viewers could not be read ({err})")
# A teen's address shows the whole kids profile; a child's leaves out "Unge".
order = ["teen", "kids"] if profile == "kids" else [profile]
viewers = [v for v in viewers if v["profile"] in order]
named = [v for v in viewers if v["name"] == wanted]
# A guest pass stops working one day, so it is only used when asked for.
lasting = [v for v in viewers if not v.get("expires_at")]
pick = (named or sorted(lasting, key=lambda v: (order.index(v["profile"]), v["created_at"])))[:1]
if not pick:
    sys.exit("no viewer address for profile " + profile + " while the shared address does not answer")
print(pick[0]["manifest_url"].removesuffix("/manifest.json").rsplit("/", 1)[1])
PY
)"
fi
addon="$base/$token"
tmdb_token_file="${TMDB_TOKEN_FILE:-$repo/data/provider-secrets/tmdb_token}"
target="${ART_DIR:-$data/$state/art}"
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
python3 -I "$here/prepare.py" "$addon" "$tmdb_token_file" "$work/input.json"
NODE_PATH="${PLAYWRIGHT_DIR:-$HOME/tools/pw}/node_modules" node "$here/render.mjs" "$work/input.json" "$work/out"
mkdir -p "$target"
for f in "$work"/out/*; do install -m 0644 "$f" "$target/.$(basename "$f").new" && mv -f "$target/.$(basename "$f").new" "$target/$(basename "$f")"; done
echo "art updated in $target"
