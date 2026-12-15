# Production smoke (read-only)

`scripts/smoke/prod-smoke.py` checks a running Media Manager without changing it.
It only sends HTTP `GET` requests and reads logs with `docker logs`; it never
uses write, destructive or provider-mutating endpoints.

## What it checks

- `GET /health/ready` answers 200.
- The schema version reported by `GET /api/v1/system/info`.
- The main and kids Stremio/Nuvio addon manifests, using the URLs returned by
  `GET /api/v1/settings/stremio`.
- Min side for one viewer, using `portal_url` from
  `GET /api/v1/settings/stremio/viewers` (the first viewer by default, or
  `--viewer NAME`).
- Every owner-only `GET` operation in `docs/reference/openapi.json`
  (`x-mm-auth: owner`) answers 200 with `Authorization: Bearer <OWNER_TOKEN>`.
  The operation list is generated from OpenAPI so new owner `GET` routes are
  covered automatically.
- `docker logs --since 30m <container>` has no `ERROR` or `panic` lines.

Path-parameter checks use an existing sample discovered from read-only list
endpoints. When production has no sample for an optional resource (for example
no Prowlarr import), the check prints `SKIP`; the script never creates data to
make a check pass. Pass `--prowlarr-import-id ID` to exercise an existing
Prowlarr import.

The owner token is read from `OWNER_TOKEN` or `--token-file`, is never printed,
and is not sent to addon manifest or Min side URLs.

## Usage

Run from the repository root:

```bash
OWNER_TOKEN="$(cat /path/to/owner-token)" \
  python3 scripts/smoke/prod-smoke.py \
  --base-url https://media.example \
  media-manager-api-1
```

Use `--viewer NAME` to choose a specific Stremio/Nuvio viewer. Other options are
documented by `python3 scripts/smoke/prod-smoke.py --help`.

The script prints one `PASS`, `FAIL` or `SKIP` line per check and exits `1` if
any check failed.
