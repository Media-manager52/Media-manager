# Encrypted backup round-trip test

`TestEncryptedBackupWorkerRoundTripIntoFreshPostgres` in
[`cmd/media-manager/backup_roundtrip_integration_test.go`](../../cmd/media-manager/backup_roundtrip_integration_test.go)
checks that an encrypted backup made by the real backup worker can be decrypted
and restored into a different, empty PostgreSQL server without changing the
stored data.

## Run it

The test is an explicit opt-in because it starts containers and downloads the
test image if it is not already present:

```sh
MEDIA_MANAGER_TEST_DATABASE_URL=opt-in \
  go test ./cmd/media-manager \
  -run '^TestEncryptedBackupWorkerRoundTripIntoFreshPostgres$' -count=1 -v
```

The value of `MEDIA_MANAGER_TEST_DATABASE_URL` is only an opt-in switch; the
test does not connect to that database. It creates both PostgreSQL servers
itself from `postgres:18.6-alpine3.24`, and removes them afterwards. It skips
when the variable is absent or when no usable Docker daemon is available. It
does not need `pg_dump`, `pg_restore` or `psql` on the host.

## What it proves

1. It migrates a first throwaway server and inserts representative rows for
   people and their encrypted addresses, a support ticket, catalog versions,
   Min liste entries and website settings.
2. It runs the backup worker's production `runBackupWorker` entry point in a
   helper process and queues an owner backup. The worker takes the dump,
   performs its isolated restore check and records the encrypted artifact as
   verified. The PostgreSQL command-line programs used by the worker run in
   the source container through test-only command shims.
3. It runs the production `backup-decrypt` entry point and restores the dump
   into a second empty container with `createdb` and `pg_restore`, without
   owners or privileges, in the same order as the manual restore procedure.
   It then runs the current migrations and checks the reported schema version.
4. It reads the row count and the complete JSON representation of every row in
   every non-bookkeeping public table on both servers. For the representative
   tables it also checks the seeded row counts explicitly. The comparison
   therefore checks values as well as counts, not just that the tables exist.

The comparison omits `audit_events`, `backup_records` and `outbox_events`.
Those are the worker's own bookkeeping, which changes after the dump has been
taken: the backup record becomes verified, its outbox event is acknowledged,
and a verification audit row is added. The data being backed up is not omitted
from either the dump or the comparison.

There is one consequence of that timing to know during a real restore. The
dump contains its own backup record in the `running` state and its unacknowledged
outbox job, because both exist while the dump is taken. A matching backup worker
started against the restored database retries that job after its old lease
expires and makes a fresh verified backup. If background work is disabled,
the restored page can keep showing that one backup as running and refuse to
queue another until it is retried. This affects backup bookkeeping only; it
does not change the restored owner data.

## What the encrypted backup does not contain

The artifact contains PostgreSQL data only. It does not protect a complete
installation. Keep these separately from the `.mmbackup` file:

- media, AltMount output, Plex libraries and the symlinks that publish media,
  download/staging files and the recycle bin;
- `.env`, `.env.integrations`, `.env.stremio` and `*_FILE` secret files,
  including the backup key and `SECRET_ENCRYPTION_KEY`. Database ciphertext
  cannot be used without those keys. `.env.stremio` holds addon settings and
  secrets such as `STREMIO_ADDON_TOKEN`, `STREMIO_KIDS_ADDON_TOKEN`,
  `STREMIO_PUBLIC_BASE_URL`, `STREMIO_MDBLIST_API_KEY` and the Plex-share
  settings;
- the generated Stremio/Nuvio addon token files `addon-token` and
  `kids-addon-token` directly under `/var/lib/media-manager/stremio` (or
  `STREMIO_DATA_DIR`) when `STREMIO_ADDON_TOKEN` and
  `STREMIO_KIDS_ADDON_TOKEN` are not supplied through `.env.stremio`. A new
  generated token changes the addon address and breaks existing Stremio/Nuvio
  install links;
- the active curated catalog configuration in
  `/var/lib/media-manager/stremio/config/catalogs.json` and
  `catalogs-kids.json`. Earlier versions are in the database, but the active
  file is not. Also copy the paths named by `CATALOG_CONFIG` or
  `KIDS_CATALOG_CONFIG` when they override those defaults;
- owner-uploaded collection tiles, logos and hero images under
  `/var/lib/media-manager/stremio/state/art` and `state-kids/art` (or the
  corresponding `USENET_STATE_DIR` and `KIDS_USENET_STATE_DIR` paths);
- other files, caches and generated snapshots under
  `/var/lib/media-manager/stremio`. Most playback history, viewers, release
  health, bans, reports, Min side data and settings now live in PostgreSQL and
  are covered, but generated catalog, sports, measure and readiness files may
  still be needed for an immediate restore. Restoring a legacy
  `*.migrated.bak` viewer or playback file is not a substitute for the database
  rows and can resurrect data that was later changed.

The encrypted backup itself and its off-site copy are also outside this list.
Download or locate the `.mmbackup` artifact and keep the key needed to decrypt
it before relying on the database copy.
