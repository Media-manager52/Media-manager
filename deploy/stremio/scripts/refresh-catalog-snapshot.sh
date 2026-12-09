#!/usr/bin/env bash
# Nightly: rebuild a profile's catalog snapshot from TMDB and the MDBList
# lists. The running addon reloads it within 30 seconds without a restart.
#
# Usage: scripts/refresh-catalog-snapshot.sh main|kids
#
# Everything lives in the addon's data folder (STREMIO_DATA_HOST_PATH, by
# default data/stremio in the Media Manager checkout): the catalog settings in
# config/ (copied from deploy/stremio/config the first time) and the live
# snapshots in catalog/catalog-snapshot.json (main) and
# kids-catalog/catalog-snapshot-kids.json (kids). A new snapshot replaces the
# live one only if it looks sane, so a TMDB or MDBList outage keeps yesterday's
# catalog instead of emptying the addon.
#
# availability.json (shared by both profiles) remembers the night each new
# film could first be watched at home, for the "available_desc" rows ("Nye
# danske film"). It is updated only together with an accepted snapshot.
#
# Cron: 45 3 * * * /path/to/media-manager/deploy/stremio/scripts/refresh-catalog-snapshot.sh main
#       15 4 * * * /path/to/media-manager/deploy/stremio/scripts/refresh-catalog-snapshot.sh kids
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../../.." && pwd)"
data="${STREMIO_DATA_HOST_PATH:-$repo/data/stremio}"
mkdir -p "$data/config"
for file in catalogs.json catalogs-kids.json; do
  [ -f "$data/config/$file" ] || cp "$here/../config/$file" "$data/config/$file"
done

case "${1:-}" in
  main) dir=$data/catalog; name=catalog-snapshot.json; config=$data/config/catalogs.json ;;
  kids) dir=$data/kids-catalog; name=catalog-snapshot-kids.json; config=$data/config/catalogs-kids.json ;;
  *) echo "usage: $0 main|kids" >&2; exit 2 ;;
esac
live="$dir/$name"
log="$dir/refresh.log"
mkdir -p "$dir"
exec >>"$log" 2>&1
echo "== $(date -Is) refresh $1"

exec 9>"$dir/.lock"
flock -n 9 || { echo "another refresh is running"; exit 0; }

# Both profiles share the availability state; the second run waits.
exec 8>"$data/.availability.lock"
flock 8
state="$data/availability.json"

tmp=""
state_tmp=""
trap 'rm -f ${tmp:+"$tmp"} ${state_tmp:+"$state_tmp"}' EXIT
tmp="$(mktemp "$dir/.snapshot.XXXXXX")"
state_tmp="$(mktemp "$data/.availability.XXXXXX")"

python3 -I "$here/gen_catalog_snapshot.py" --config "$config" --out "$tmp" \
  --availability-state "$state" --availability-state-out "$state_tmp"

install_state() {
  # Empty when the run did not update it (a watch-provider outage).
  if [ -s "$state_tmp" ]; then
    chmod 644 "$state_tmp"
    mv "$state_tmp" "$state"
  fi
}

if [ ! -f "$live" ]; then
  chmod 644 "$tmp"
  mv "$tmp" "$live"
  install_state
  echo "installed the first snapshot"
  exit 0
fi

# Exit 0: changed and sane. 3: unchanged. 1: suspicious, keep the old one.
set +e
python3 -I - "$live" "$tmp" <<'PY'
import json, sys
old = json.load(open(sys.argv[1]))["catalogs"]
new = json.load(open(sys.argv[2]))["catalogs"]
titles = lambda c: {item["id"] for items in c.values() for item in items}
print(f"catalogs {len(old)} -> {len(new)}, titles {len(titles(old))} -> {len(titles(new))}")
# A row that shrinks to a quarter usually means a filter or source broke.
for row, items in sorted(old.items()):
    if len(items) >= 20 and len(new.get(row) or []) < len(items) / 4:
        print(f"WARNING: row {row} shrank {len(items)} -> {len(new.get(row) or [])}")
if len(new) < 0.9 * len(old) or len(titles(new)) < 0.8 * len(titles(old)):
    print("new snapshot lost too much; keeping the current one")
    sys.exit(1)
sys.exit(3 if new == old else 0)
PY
status=$?
set -e
case $status in
  3) install_state; echo "unchanged"; exit 0 ;;
  0) ;;
  *) exit 1 ;;
esac

chmod 644 "$tmp"
mv "$tmp" "$live"
install_state
echo "installed new snapshot"

echo "the addon will reload the snapshot within 30 seconds"

# Keep the log short.
tail -n 2000 "$log" > "$log.tmp" && mv "$log.tmp" "$log"
