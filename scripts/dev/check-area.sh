#!/usr/bin/env bash
# Run from the Media Manager checkout to test. No git writes, hand-in or deployment.
#   scripts/dev/check-area.sh playback [--browser]
set -euo pipefail
root=$(git rev-parse --show-toplevel)
cd "$root"
[[ -f scripts/dev/areas.conf && -f web/tests/browser/playback.spec.ts ]] || {
  echo "Run inside a Media Manager checkout." >&2; exit 2;
}
area=${1:-}
if [[ -z "$area" || "$area" == --help ]]; then
  echo 'Usage: check-area.sh <area> [--browser]'
  awk -F' *[|]' '/^[a-z]/{print $1}' scripts/dev/areas.conf
  if ! grep -q '^playback ' scripts/dev/areas.conf; then echo playback; fi
  exit 0
fi
if [[ $# -gt 2 || ( $# -eq 2 && $2 != --browser ) || ! "$area" =~ ^[a-z]+$ ]]; then
  echo 'Expected an area name and optional --browser.' >&2; exit 2
fi
export GOFLAGS=-mod=readonly
# Select only tests that belong to this area. Cross-cutting changes also need
# the callers' tests and the normal full verification before deployment.
units=()
browser=()
case "$area" in
  playback)
    if [[ -d internal/stremio/internal/playback ]]; then
      scripts/dev/test-area.sh playback
      units=(src/features/playback/ src/lib/streaming-summary.test.ts)
    else
      # Checkouts predating the extraction have the same behavior tests.
      units=(src/lib/playback.test.ts src/lib/playback-stats.test.ts src/lib/streaming-summary.test.ts)
    fi
    names=$(sed -nE 's/^func (Test[A-Za-z0-9_]+)\(t \*testing\.T\).*/\1/p' internal/stremio/playback_test.go | paste -sd'|' -)
    [[ -n "$names" ]] || { echo 'No playback integration tests found.' >&2; exit 1; }
    go test -count=1 -race -run "^($names)\$" ./internal/stremio
    browser=(playback.spec.ts)
    ;;
  library) units=(library-filter library-gaps file-sort file-quality title-facts season-coverage); browser=(title-files files-sort missing);;
  settings) units=(setup plex-access altmount-switch usenet-servers); browser=(settings-a11y settings-delete usenet-servers);;
  overview) units=(overview-tiles error-log calendar-groups); browser=(overview-summary error-log calendar);;
  backups) units=(backup-evidence); browser=(round1-backups);;
  adoption) units=(adoption); browser=(adoption);;
  commissioning) units=(indexers); browser=(usenet-servers);;
  rounds) units=(workflow-explanation action-reasons); browser=(workflow-recovery actions);;
  search) units=(candidate-reasons indexers); browser=(explanation);;
  stremio) units=(streaming-summary support); browser=(stremio-addon stremio-settings streaming-settings);;
esac
if [[ "$area" != playback ]]; then
  if ! awk -F' *[|]' -v area="$area" '$1==area {ok=1} END{exit !ok}' scripts/dev/areas.conf; then
    echo "Unknown area: $area" >&2; exit 2
  fi
  # The existing area runner creates an isolated database when needed.
  env -u MEDIA_MANAGER_TEST_DATABASE_URL -u DATABASE_URL scripts/dev/test-area.sh "$area"
fi
cd web
if (( ${#units[@]} )); then
  npm run -s test -- "${units[@]}"
else
  echo "Go area only. No focused web unit tests configured for $area."
fi
if [[ "${2:-}" == --browser ]]; then
  if (( ! ${#browser[@]} )); then
    echo "No browser suite mapped for $area. Select the affected view separately." >&2; exit 2
  fi
  npm run -s build
  CI=1 npm run -s test:browser -- "${browser[@]}"
fi
