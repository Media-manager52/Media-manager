import { expect, test, type Page } from "@playwright/test"

import { mockApi } from "./mock-api"

/** What the server answers on a new installation that is only used with Nuvio and Stremio. */
async function streamingOnly(page: Page) {
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  await page.route("**/api/v1/setup/status", (route) => route.fulfill({ json: { data: {
    complete: false, secret_storage_enabled: true, servarr_enabled: true, seerr_intake_enabled: false,
    steps: [
      { id: "altmount", done: true, optional: false, detail: "AltMount" },
      { id: "usenet", done: false, optional: false, detail: "Add your news-server login under Usenet servers" },
      { id: "indexer", done: false, optional: false, detail: "Add an indexer and commission it" },
      { id: "metadata", done: false, optional: false, detail: "Add TMDB under Connections; the catalogs in Nuvio and Stremio stay empty without it" },
      { id: "player", done: true, optional: false, detail: "1 people" },
    ],
  } } }))
}

test("without the Plex library the guide asks for nothing from Plex", async ({ page }) => {
  await mockApi(page)
  await streamingOnly(page)
  await page.goto("/kom-i-gang")
  await expect(page.getByText(/afspil en film i Nuvio eller Stremio/)).toBeVisible()
  await expect(page.getByText("Tilføj en gratis TMDB-nøgle under Forbindelser. Uden den er alle rækker i Nuvio og Stremio tomme.")).toBeVisible()
  await expect(page.getByText("1 person har sin egen adresse.")).toBeVisible()
  await expect(page.locator("main").getByText(/Plex|Standardprofil|mappe/i)).toHaveCount(0)
})

test("the overview without the Plex library says how far the set-up is", async ({ page }) => {
  await mockApi(page)
  await streamingOnly(page)
  await page.goto("/")
  await expect(page.getByText("Hvad der sker i Nuvio og Stremio lige nu, og hvad der kræver dig.")).toBeVisible()
  const banner = page.getByRole("link", { name: /Opsætningen er ikke færdig/ })
  await expect(banner).toContainText("2 af 5 trin er klaret")
  await banner.click()
  await expect(page).toHaveURL(/\/kom-i-gang$/)
})

test("the overview says that AltMount does not answer, not that the set-up is unfinished", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/setup/status", (route) => route.fulfill({ json: { data: { complete: false, steps: [
    { id: "altmount", done: true, optional: false, detail: "AltMount" },
    { id: "usenet", done: false, optional: false, detail: "AltMount did not answer: connection refused" },
    { id: "indexer", done: true, optional: false, detail: "Indexer" },
  ] } } }))
  await page.goto("/")
  const banner = page.getByRole("link", { name: /AltMount svarer ikke/ })
  await expect(banner).toBeVisible()
  await expect(page.getByText("Opsætningen er ikke færdig")).toHaveCount(0)
  await banner.click()
  await expect(page).toHaveURL(/\/indstillinger\/usenet-servere$/)
})

test.describe("Kataloger says why the rows are empty or old", () => {
  const catalog = (overrides: Record<string, unknown>) => ({
    profile: "main", mdblist: false, outcome: "failed", running: false, last_attempt: "2026-12-22T03:45:00+01:00", snapshot_at: "", next_night: "2026-12-23T03:45:00+01:00",
    log: ["== 22-12-2026 03:45 main ==", "Traceback (most recent call last):", 'RuntimeError: HTTP 401: {"status_code":7}', "exit status 1"], shrunk: {}, rows: [{ id: "films", name: "Ugens film", library: "Film", title_count: 0, titles: [] }],
    ...overrides,
  })
  const open = async (page: Page, overrides: Record<string, unknown>) => {
    await mockApi(page)
    await page.route("**/api/v1/system/catalogs?*", (route) => route.fulfill({ json: { data: [catalog(overrides)] } }))
    await page.goto("/kataloger")
    await expect(page.getByRole("heading", { level: 1, name: "Kataloger" })).toBeVisible()
  }

  test("a missing TMDB key", async ({ page }) => {
    await open(page, { missing_tmdb: true })
    const warning = page.getByRole("alert")
    await expect(warning).toContainText("Rækkerne er tomme, fordi Media Manager mangler en TMDB-nøgle")
    await expect(warning.getByRole("link", { name: "Tilføj TMDB under Forbindelser" })).toHaveAttribute("href", "/indstillinger/forbindelser")
    await expect(page.getByRole("button", { name: "Byg nu" })).toBeDisabled()
  })

  test("a rejected TMDB key while the previous catalog is still shown", async ({ page }) => {
    await open(page, { snapshot_at: "2026-12-21T03:45:00+01:00" })
    await expect(page.getByRole("alert")).toHaveText("Det seneste byggeri mislykkedes. TMDB afviste nøglen. Ret den under Forbindelser. Nuvio og Stremio viser stadig det forrige katalog.")
    await expect(page.getByRole("button", { name: "Byg nu" })).toBeEnabled()
  })
})

test("Kvalitetsprofiler explains an empty page instead of showing nothing", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/settings/quality-profiles", (route) => route.fulfill({ json: { data: [] } }))
  await page.goto("/indstillinger/profiler")
  await expect(page.getByText("Ingen kvalitetsprofiler endnu")).toBeVisible()
  await expect(page.locator("main").getByRole("link", { name: "Kom i gang" })).toHaveAttribute("href", "/kom-i-gang")
})
