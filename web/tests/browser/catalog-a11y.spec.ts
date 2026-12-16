import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { mockApi, type MockReleaseBan, type MockSupportTicket } from "./mock-api"

const now = new Date().toISOString()

const catalogConfig = {
  libraries: [
    { id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære", home: true, sort: "popularity" }, { id: "b", name: "Nye" }] },
    { id: "serier", name: "Serier", type: "series", rows: [{ id: "c", name: "Danske serier" }, { id: "d", name: "Udenlandske serier", enabled: false }] },
  ],
}

const collections = [
  {
    id: "c", title: "Biblioteker", folders: [
      { id: "mm-film", title: "Film", emoji: "🎬", own_cover: false, own_logo: false, rows: 4, hero: "" },
      { id: "mm-series", title: "Serier", cover: "https://image.example.test/cover.jpg", own_cover: true, own_logo: true, logo: "https://image.example.test/logo.png", rows: 2, hero: "https://image.example.test/hero.jpg" },
    ],
  },
]

const tickets: MockSupportTicket[] = [
  {
    id: "t1", viewer: "Liv", profile: "kids", title: "Frost", kind: "movie", category: "danish_audio",
    message: "Kun engelsk", status: "open", reply: "", created_at: now,
    telemetry: { release: "Frost.2013.1080p.WEB", source: "Usenet", indexer: "NZBgeek", quality: "1080p", size_bytes: 6_000_000_000, duration_seconds: 6000, peak_bits_per_second: 20_000_000, position_bytes: 300_000_000 },
    actions: [{
      id: "a1", kind: "ban_release", status: "applied", release: "Frost.2013.ENGLISH.1080p",
      detail: "Udgaven har ingen dansk tale og er skjult for denne titel, indtil du fortryder.",
      undo_key: "frost2013english1080p|movie:tt2294629", created_at: now,
    }],
  },
]

const bans: MockReleaseBan[] = [
  { key: "frost2013english1080p", release: "Frost.2013.ENGLISH.1080p", reason: "Fejlrapport: Mangler dansk tale", created_at: now },
]

const pages: Array<[string, string, string]> = [
  ["/kataloger", "Kataloger", "Ugens film"],
  ["/kataloger/studie", "Katalogstudie", "Film"],
  ["/kataloger/samlinger", "Samlinger", "Biblioteker"],
  ["/fejlrapporter", "Fejlrapporter", "Frost"],
]

const viewports: Array<[string, { width: number; height: number }]> = [
  ["desktop", { width: 1280, height: 800 }],
  ["390x844", { width: 390, height: 844 }],
]

for (const [viewportName, viewport] of viewports) {
  test.describe(viewportName, () => {
    test.use({ viewport })
    for (const [path, heading, section] of pages) {
      test(`${path} passes the axe check at ${viewportName}`, async ({ page }) => {
        test.skip(test.info().project.name !== "desktop", "the spec sets its own desktop and phone viewports")
        await page.emulateMedia({ colorScheme: "dark" })
        await mockApi(page, { supportTickets: tickets, releaseBans: bans })
        await page.route("**/api/v1/system/catalogs/main/config", (route) => route.fulfill({ json: { data: { profile: "main", config: catalogConfig, follows_builtin: false, versions: [{ id: "v1", note: "Før redigeringen", created_at: now }] } } }))
        await page.route("**/api/v1/system/nuvio-collections/main", (route) => route.fulfill({ json: { data: collections } }))
        await page.goto(path)
        await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible()
        if (path === "/kataloger") await expect(page.getByLabel("Søg i katalogrækker")).toBeVisible()
        if (path === "/kataloger/studie") await expect(page.getByLabel("Navn på rækken Populære")).toBeVisible()
        if (path === "/kataloger/samlinger") await expect(page.getByText("Biblioteker").first()).toBeVisible()
        if (path === "/fejlrapporter") await expect(page.getByText(section).first()).toBeVisible()
        await page.waitForLoadState("networkidle")
        const results = await new AxeBuilder({ page }).analyze()
        expect(results.violations.map((violation) => ({
          id: violation.id,
          nodes: violation.nodes.map((node) => `${node.target.join(" ")}: ${node.failureSummary ?? violation.help}`),
        }))).toEqual([])
      })
    }
  })
}

test("Kataloger shows the profile card with metadata grid, row accordion and build log", async ({ page }) => {
  await mockApi(page)
  await page.goto("/kataloger")
  await expect(page.getByRole("heading", { level: 1, name: "Kataloger" })).toBeVisible()
  await expect(page.getByRole("heading", { level: 2, name: "Børneprofil" })).toBeVisible()
  for (const label of ["Aktivt katalog", "Næste natbyggeri", "Seneste forsøg", "MDBList-nøgle"]) {
    await expect(page.getByText(label, { exact: true })).toBeVisible()
  }
  const row = page.getByRole("button", { name: /Ugens film/ })
  await expect(row).toHaveAttribute("aria-expanded", "false")
  await row.click()
  await expect(row).toHaveAttribute("aria-expanded", "true")
  await expect(page.getByText("Prøvefilmen", { exact: true })).toBeVisible()
  await expect(page.getByText("uændret", { exact: true })).toBeHidden()
  await page.getByText("Byggelog · seneste 50 linjer", { exact: true }).click()
  await expect(page.getByText("uændret", { exact: true })).toBeVisible()
})
