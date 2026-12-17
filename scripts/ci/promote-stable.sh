#!/usr/bin/env bash
# Points the `stable` tag of the API and UI images at a published release.
# The Release workflow verifies the GitHub release before running this script.
# The self-updating Cosmos app runs `media-manager-api:stable`, so it only ever
# receives released code. The release's `sha-<commit>` manifest is copied
# byte for byte, so `stable` has exactly the release's digest.
# Usage: promote-stable.sh v0.1.0-beta.N   (needs GHCR_TOKEN with packages:write)
set -euo pipefail
tag="${1:?release tag}"
[[ "${tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-beta\.[0-9]+)?$ ]] || { echo "not a release tag: ${tag}" >&2; exit 1; }
[[ "${GITHUB_REPOSITORY:-}" == "Media-manager52/Media-manager" ]]
commit="$(git rev-parse --verify "refs/tags/${tag}^{commit}")"
[[ "${commit}" =~ ^[0-9a-f]{40}$ ]]
owner="${GITHUB_REPOSITORY_OWNER:?}"
accept='application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json'
work="$(mktemp -d)"
trap 'rm -rf -- "${work}"' EXIT
for component in api ui; do
  repo="${owner,,}/media-manager-${component}"
  token="$(curl -fsS --max-time 30 -u "${owner}:${GHCR_TOKEN:?}" "https://ghcr.io/token?service=ghcr.io&scope=repository:${repo}:pull,push" | jq -r '.token // empty')"
  [[ -n "${token}" ]] || { echo "no registry token for ${repo}" >&2; exit 1; }
  curl -fsS --max-time 60 -D "${work}/headers" -o "${work}/manifest" \
    -H "Authorization: Bearer ${token}" -H "Accept: ${accept}" \
    "https://ghcr.io/v2/${repo}/manifests/sha-${commit}"
  media_type="$(tr -d '\r' <"${work}/headers" | awk -F': ' 'tolower($1)=="content-type"{print $2}' | tail -1)"
  digest="sha256:$(sha256sum "${work}/manifest" | cut -d' ' -f1)"
  [[ -n "${media_type}" ]]
  curl -fsS --max-time 60 -X PUT -o /dev/null \
    -H "Authorization: Bearer ${token}" -H "Content-Type: ${media_type}" \
    --data-binary "@${work}/manifest" \
    "https://ghcr.io/v2/${repo}/manifests/stable"
  stable="$(curl -fsS --max-time 30 -I -H "Authorization: Bearer ${token}" -H "Accept: ${accept}" \
    "https://ghcr.io/v2/${repo}/manifests/stable" | tr -d '\r' | awk -F': ' 'tolower($1)=="docker-content-digest"{print $2}' | tail -1)"
  [[ "${stable}" == "${digest}" ]] || { echo "stable for ${repo} is ${stable}, expected ${digest}" >&2; exit 1; }
  # shellcheck disable=SC2016 # backticks are Markdown in the step summary
  printf '`ghcr.io/%s:stable` -> `%s` (%s, commit %s)\n' "${repo}" "${digest}" "${tag}" "${commit:0:12}" | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
done
