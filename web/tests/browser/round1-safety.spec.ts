import { expect, test, type Page } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

test.beforeEach(async ({ page }) => {
  await page.route("**/*", (route) => new URL(route.request().url()).hostname === "127.0.0.1" ? route.fallback() : route.abort())
})

test("library status failure keeps the filter, never claims success, and can be retried", async ({ page }) => {
  const writes = await mockApi(page)
  let failed = true
  await page.route("**/api/v1/library*", (route) => failed
    ? route.fulfill({ status: 503, json: { error: { code: "database_error", message: "status unavailable" } } })
    : route.fulfill({ json: { data: {
      items: [{ id: ids.movie, kind: "movie", title: "Testfilmen", year: 2024, identities: [], status: { media_id: ids.movie, in_plex: false, missing: 1, attention: false } }],
      total: 1, limit: 120, offset: 0, unknown: 0, folders: [],
      kind_counts: { all: 2, movies: 1, series: 1 }, status_counts: { all: 2, missing: 1, attention: 0, not_fetched: 0 },
    } } }))
  await page.goto("/bibliotek?status=mangler")
  await expect(page.getByRole("radiogroup", { name: "Status" })).toBeVisible()
  await expect(page.getByRole("alert")).toContainText("Kunne ikke hente data")
  await expect(page.getByText("Intet mangler. Alt, der ventes på, ligger i Plex.")).toHaveCount(0)
  failed = false
  await page.getByRole("button", { name: "Prøv igen" }).click()
  await expect(page.getByRole("link", { name: /Testfilmen/ })).toBeVisible()
  await expect(page.getByRole("alert")).toHaveCount(0)
  expect(writes).toEqual([])
})

test("pending and incomplete status are unknown rather than an empty successful filter", async ({ page }) => {
  await mockApi(page)
  let release!: () => void
  const pending = new Promise<void>((resolve) => { release = resolve })
  await page.route("**/api/v1/library*", async (route) => {
    await pending
    await route.fulfill({ json: { data: {
      items: [], total: 0, limit: 120, offset: 0, unknown: 2, folders: [],
      kind_counts: { all: 2, movies: 1, series: 1 }, status_counts: { all: 2, missing: 0, attention: 0, not_fetched: 0 },
    } } })
  })
  await page.goto("/bibliotek?status=mangler")
  await expect(page.getByRole("radiogroup", { name: "Status" })).toBeVisible()
  await expect(page.getByText(/Alt, der ventes på/)).toHaveCount(0)
  release()
  await expect(page.getByText(/Status mangler for 2 titler/)).toBeVisible()
  await expect(page.getByText(/Alt, der ventes på/)).toHaveCount(0)
})

test("saved setup does not claim tested connections or a completed acquisition", async ({ page }) => {
  const writes = await mockApi(page)
  await page.route("**/api/v1/setup/status", (route) => route.fulfill({ json: { data: {
    complete: true, secret_storage_enabled: true, servarr_enabled: false, seerr_intake_enabled: false,
    steps: ["plex", "altmount", "indexer", "movie_root", "series_root", "movie_profile", "series_profile"].map((id) => ({ id, done: true, optional: false, detail: "Saved" })),
  } } }))
  await page.goto("/kom-i-gang")
  await expect(page.getByText("Den nødvendige opsætning er gemt")).toBeVisible()
  await expect(page.getByText(/Tryk Test forbindelser/)).toBeVisible()
  await expect(page.getByText("Alt det nødvendige er klar")).toHaveCount(0)
  expect(writes).toEqual([])
})

test("Test forbindelser shows what answered now, per connection", async ({ page }) => {
  await mockApi(page)
  const component = (id: string, kind: string, enabled = true) => ({ id, kind, name: kind, enabled, is_default: true, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", configuration_state: "configured", consecutive_failure: 0 })
  await page.route("**/api/v1/system/health", (route) => route.fulfill({ json: { data: { database_state: "ready", database_latency_ms: 1, schema_version: 55, expected_schema: 55, outbox: { pending: 0, due: 0, retrying: 0 }, components: [component("c-plex", "plex"), component("c-altmount", "altmount"), component("c-seerr", "seerr", false)], mounts: [], checked_at: "2026-11-09T12:00:00Z" } } }))
  await page.route("**/api/v1/setup/status", (route) => route.fulfill({ json: { data: {
    complete: true, secret_storage_enabled: true, servarr_enabled: false, seerr_intake_enabled: false,
    steps: ["plex", "altmount", "seerr"].map((id) => ({ id, done: true, optional: false, detail: "Saved" })),
  } } }))
  const checked: string[] = []
  await page.route("**/api/v1/settings/integrations/*/check", (route) => {
    checked.push(route.request().url())
    return route.request().url().includes("c-altmount")
      ? route.fulfill({ status: 502, json: { error: { code: "upstream", message: "AltMount did not answer" } } })
      : route.fulfill({ json: { data: { ok: true, detail: "Plex answered and shows 2 libraries" } } })
  })
  // Connections that were never tested are tested once when the page opens.
  await page.goto("/kom-i-gang")
  await expect(page.getByText(/Testet lige nu: virker\./)).toHaveCount(1)
  await expect(page.getByText(/Testet lige nu: virker ikke\./)).toHaveCount(1)
  await expect(page.getByText("Ikke testet endnu")).toHaveCount(0)
  expect(checked).toHaveLength(2)
  await page.getByRole("button", { name: "Test forbindelser" }).click()
  await expect.poll(() => checked.length).toBe(4)
  await expect(page.getByText(/Testet lige nu: virker\./)).toHaveCount(1)
})

test("tested connections are not tested again just by opening the page", async ({ page }) => {
  await mockApi(page)
  const component = (id: string, kind: string) => ({ id, kind, name: kind, enabled: true, is_default: true, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", configuration_state: "configured", consecutive_failure: 0, last_check_at: "2026-11-09T11:00:00Z", last_check_ok: true })
  await page.route("**/api/v1/system/health", (route) => route.fulfill({ json: { data: { database_state: "ready", database_latency_ms: 1, schema_version: 55, expected_schema: 55, outbox: { pending: 0, due: 0, retrying: 0 }, components: [component("c-plex", "plex"), component("c-altmount", "altmount")], mounts: [], checked_at: "2026-11-09T12:00:00Z" } } }))
  await page.route("**/api/v1/setup/status", (route) => route.fulfill({ json: { data: {
    complete: true, secret_storage_enabled: true, servarr_enabled: false, seerr_intake_enabled: false,
    steps: ["plex", "altmount"].map((id) => ({ id, done: true, optional: false, detail: "Saved" })),
  } } }))
  const checked: string[] = []
  await page.route("**/api/v1/settings/integrations/*/check", (route) => {
    checked.push(route.request().url())
    return route.fulfill({ json: { data: { ok: true, detail: "Plex answered and shows 2 libraries" } } })
  })
  await page.goto("/kom-i-gang")
  await expect(page.getByText(/Testet senest/)).toHaveCount(2)
  expect(checked).toEqual([])
})

async function seriesFiles(page: Page, tokens: string[]) {
  const writes = await mockApi(page)
  // Deliberately equal display names: identity must come from root_id/edition.
  const roots = [
    { id: "series-standard", media_kind: "series", name: "Serier", edition: "standard", enabled: true, is_default: true },
    { id: "series-4k", media_kind: "series", name: "Serier", edition: "4k", enabled: true, is_default: false },
  ]
  await page.route("**/api/v1/settings/library-roots", (route) => route.fulfill({ json: { data: roots } }))
  await page.route("**/api/v1/settings/quality-profiles", (route) => route.fulfill({ json: { data: [{ id: "series-profile", media_kind: "series", name: "Dansk", enabled: true, is_default: true }] } }))
  await page.route(`**/api/v1/media/${ids.series}/detail`, (route) => route.fulfill({ json: { data: {
    media: { id: ids.series, kind: "series", title: "Testserien", year: 2020, identities: [{ namespace: "tmdb", value: "77" }], metadata: { season_count: 1 } },
    workflows: [], seasons: [{ number: 1, expected_episodes: 2, episodes: [{ number: 1 }, { number: 2 }] }],
    files: tokens.map((token, index) => ({ id: `file-${index}`, media_id: ids.series, media_kind: "series", title: "Testserien", root_id: roots[0].id, root_name: roots[0].name, edition: "standard", state: "current", plex_confirmed: true, variant: "season:01", origin: "altmount", quality_evidence: {}, destination_relative: `Show (2020)/Season 01/Show (2020) - ${token}.mkv` })),
  } } }))
  await page.goto(`/bibliotek/${ids.series}`)
  await page.getByRole("button", { name: "Tilføj sæson", exact: true }).click()
  return writes
}

test("complete standard season never blocks an absent 4K edition", async ({ page }) => {
  const writes = await seriesFiles(page, ["S01E01", "S01E02"])
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("button", { name: "1 · i Plex", exact: true })).toBeDisabled()
  await dialog.getByLabel("Bibliotek").selectOption("series-4k")
  await expect(dialog.getByRole("button", { name: "1", exact: true })).toBeEnabled()
  expect(writes).toEqual([])
})

test("duplicate files cannot make a partial season look complete", async ({ page }) => {
  await seriesFiles(page, ["S01E01", "S01E01"])
  await expect(page.getByRole("dialog").getByRole("button", { name: "1", exact: true })).toBeEnabled()
})

test("one confirmed multi-episode file covers its exact episode range", async ({ page }) => {
  await seriesFiles(page, ["S01E01-E02"])
  await expect(page.getByRole("dialog").getByRole("button", { name: "1 · i Plex", exact: true })).toBeDisabled()
})
