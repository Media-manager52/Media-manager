# Versioning and image identity

This document defines the contract every Media Manager release follows. The
latest published release and its verified image digests are listed in the
[release records index](../README.md#releases) and on the
[GitHub releases page](https://github.com/Media-manager52/Media-manager/releases).
Each release's durable record carries its exact identity, image digests and
upgrade notes.

## Versions

- Product version: semantic version `0.1.0-beta.N` (pre-release).
- Git tag: `v0.1.0-beta.N`.
- Update the README's **Latest beta** link to the matching published tag with each beta release.
- `MEDIA_MANAGER_VERSION` embeds the same value in the API binary and image
  labels; `MEDIA_MANAGER_COMMIT` embeds the exact Git commit. The automated
  publish workflow labels image builds `github-<sha12>` for traceability; a
  release installation sets the product version explicitly.
- The compose project remains `media-manager`; container names remain
  `media-manager-api-1`, `media-manager-ui-1`, and `media-manager-postgres-1`.
- Database schema is forward-only. A release document must state its required
  schema and the previous compatible image digest.

## Images

Published images are immutable by commit:

```text
ghcr.io/media-manager52/media-manager-api:sha-<40-char-commit>
ghcr.io/media-manager52/media-manager-ui:sha-<40-char-commit>
```

The publish job also maintains `main` and `latest`, but release installations
must use the `sha-...` tag or a registry digest, never `main`/`latest`. The
release record must include both index digests and both platform manifest
digests. Those records are the canonical digest history; do not duplicate the
full history in this guide.

Publishing a GitHub release also points `stable` at the release's two index
digests. The [Release workflow](../../.github/workflows/release.yml) verifies
that the tag names a published GitHub release, checks out that tag's commit and
runs [`scripts/ci/promote-stable.sh`](../../scripts/ci/promote-stable.sh). The
script copies the immutable `sha-<commit>` index manifests byte-for-byte into
`stable` through the GHCR registry API and verifies the resulting digest.
`stable` is the one moving tag meant for installs that update themselves: the
Cosmos app runs `media-manager-api:stable`, so it only ever receives released
code.

## License

The product is `AGPL-3.0-only`. Every published image contains the unmodified
[`LICENSE`](../../LICENSE) and [`THIRD_PARTY_NOTICES.md`](../../THIRD_PARTY_NOTICES.md)
under `/usr/share/doc/media-manager/`, and carries the
`org.opencontainers.image.licenses="AGPL-3.0-only"` label. The corresponding
source is <https://github.com/Media-manager52/Media-manager>. Release checks must
verify the label and both files in the published image.

## Supported platform for beta

- Linux `amd64` only.
- Docker Engine with Compose v2.24 or later (`include` and `!reset` are used by
  `compose.release.yaml`).
- PostgreSQL 18.6 Alpine is the tested database image.
- ARM64 is explicitly out of scope for v0.1.0 Beta.

## Upgrade and rollback

1. Record the current image digests and schema.
2. Create and verify an encrypted backup; retain its encryption key separately.
3. Pull the next immutable image pair and recreate only API/UI, or use the
   verified deployment broker for production.
4. Migrations run transactionally at API startup. Wait for `/health/ready` with
   the expected schema.
5. Rollback to the previous image requires restoring the pre-upgrade database
   backup into a fresh database. An older image must not run against a database
   migrated to a newer schema.
