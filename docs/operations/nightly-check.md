# Nightly check

`ops/nightly-check.json` is the read-only list used by the nightly check of a
running Media Manager. The check opens each page and calls each API endpoint,
without changing anything or contacting providers.

## What is in the list

- **Pages** are the fixed pages from `web/src/routes.tsx` that are always
  available. Pages with an id in the path (for example a title or a workflow)
  are left out because they need real data to open. Pages owned by the Plex
  module ("Plex og bibliotek") are left out too, because they are hidden when
  the owner turns that module off under Indstillinger → Moduler.
- Each page has 1–10 `expect` texts that are always visible (headings, tabs and
  buttons), never counts or titles from the current data. Add
  `"viewports": ["desktop"]` only when the page cannot be checked on a phone.
- **API** entries are fixed `GET` endpoints marked `effect: read` in
  `internal/httpapi/api_catalog.go`: they never change state and never contact
  an external provider. Endpoints with path parameters are left out because
  they need an existing id.

## Keeping it current

`web/src/nightly-check.test.ts` reads `web/src/routes.tsx` and fails if a fixed,
non-Plex page is missing from the JSON (or if the JSON lists a page that no
longer exists). Run it with the normal web tests:

```bash
cd web && npm test -- src/nightly-check.test.ts
```

When the API catalog changes, update the `api` list from the fixed `GET`
endpoints with `Effect: effectRead` that answer 200 without requiring
configuration.
