import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

const pages: Array<[string, string]> = [
  ["/", "Oversigt"],
  ["/afspilning", "Afspilning"],
  ["/kataloger", "Kataloger"],
  ["/handling", "Kræver handling"],
  ["/bibliotek", "Bibliotek"],
  ["/bibliotek?type=film", "Film"],
  ["/bibliotek?type=serier", "Serier"],
  ["/bibliotek/mangler", "Find manglende"],
  ["/bibliotek/mangler?vis=aeldre", "Find manglende"],
  ["/bibliotek/mangler?vis=film", "Find manglende"],
  [`/bibliotek/${ids.movie}`, "Testfilmen"],
  [`/bibliotek/${ids.series}`, "Testserien"],
  ["/tilfoej", "Tilføj film eller serie"],
  ["/anmodninger", "Anmodninger"],
  ["/arbejde?vis=handling", "Arbejde"],
  [`/arbejde/${ids.attention}`, "Testfilmen · Film"],
  ["/kalender", "Kalender"],
  ["/kilder", "Kilder"],
  ["/lister", "Lister"],
  ["/indstillinger/profiler", "Indstillinger"],
  ["/indstillinger/biblioteker", "Indstillinger"],
  ["/indstillinger/seerr", "Indstillinger"],
  ["/indstillinger/moduler", "Indstillinger"],
  ["/indstillinger/notifikationer", "Indstillinger"],
  ["/indstillinger/forbindelser", "Indstillinger"],
  ["/indstillinger/usenet-servere", "Indstillinger"],
  ["/indstillinger/stremio", "Indstillinger"],
  ["/indstillinger/overtag", "Indstillinger"],
  ["/kom-i-gang", "Kom i gang"],
  ["/system", "System"],
  ["/system/altmount", "System"],
  ["/system/koe", "System"],
  ["/system/backup", "System"],
  ["/system/reparationer", "System"],
  ["/system/aktivitet", "System"],
  ["/system/server", "System"],
  ["/system/opgaver", "System"],
  ["/system/papirkurv", "System"],
  ["/bibliotek/filer", "Filer"],
  ["/bibliotek/samlinger", "Titelsamlinger"],
  ["/system/log", "System"],
  ["/fejl", "Fejllog"],
  ["/fejlrapporter", "Fejlrapporter"],
  ["/kataloger/studie", "Katalogstudie"],
  ["/kataloger/samlinger", "Samlinger"],
  ["/klargoering", "Klargøring"],
]

for (const [path, heading] of pages) {
  test(`${path} renders without errors or accessibility violations`, async ({ page }) => {
    const errors: string[] = []
    page.on("pageerror", (error) => errors.push(error.message))
    page.on("console", (message) => {
      if (message.type() === "error") errors.push(`${message.text()} ${message.location().url}`.trim())
    })
    await mockApi(page)
    await page.goto(path)
    await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible()
    await page.waitForLoadState("networkidle")
    expect(errors).toEqual([])
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, "no horizontal page scroll").toBeLessThanOrEqual(1)
    const results = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
    const serious = results.violations.filter((violation) => violation.impact === "serious" || violation.impact === "critical")
    expect(serious.map((violation) => `${violation.id}: ${violation.nodes.map((node) => node.target.join(" ")).join(", ")}`)).toEqual([])
  })
}

test("every owner page in the top menu can be opened from the menu", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "the desktop navigation is shown only on desktop")
  await mockApi(page)
  await page.goto("/")
  const menu = page.getByRole("navigation", { name: "Hovedmenu" })
  const destinations: Array<[string, string, string]> = [
    ["/", "/", "Oversigt"],
    ["/afspilning", "/afspilning", "Afspilning"],
    ["/fejlrapporter", "/fejlrapporter", "Fejlrapporter"],
    ["/kataloger", "/kataloger", "Kataloger"],
    ["/klargoering", "/klargoering", "Klargøring"],
    ["/bibliotek", "/bibliotek", "Bibliotek"],
    ["/bibliotek?type=film", "/bibliotek", "Film"],
    ["/bibliotek?type=serier", "/bibliotek", "Serier"],
    ["/bibliotek/mangler", "/bibliotek/mangler", "Find manglende"],
    ["/bibliotek/filer", "/bibliotek/filer", "Filer"],
    ["/bibliotek/samlinger", "/bibliotek/samlinger", "Titelsamlinger"],
    ["/tilfoej", "/tilfoej", "Tilføj film eller serie"],
    ["/kalender", "/kalender", "Kalender"],
    ["/handling", "/handling", "Kræver handling"],
    ["/anmodninger", "/anmodninger", "Anmodninger"],
    ["/arbejde", "/arbejde", "Arbejde"],
    ["/lister", "/lister", "Lister"],
    ["/fejl", "/fejl", "Fejllog"],
    ["/kilder", "/kilder", "Kilder"],
    ["/indstillinger", "/indstillinger/profiler", "Indstillinger"],
    ["/system", "/system", "System"],
    ["/kom-i-gang", "/kom-i-gang", "Kom i gang"],
  ]
  const dropdowns: Record<string, string> = {
    "/bibliotek": "Bibliotek",
    "/bibliotek?type=film": "Bibliotek",
    "/bibliotek?type=serier": "Bibliotek",
    "/bibliotek/mangler": "Bibliotek",
    "/bibliotek/filer": "Bibliotek",
    "/bibliotek/samlinger": "Bibliotek",
    "/tilfoej": "Bibliotek",
    "/kalender": "Bibliotek",
    "/anmodninger": "Opgaver",
    "/arbejde": "Opgaver",
    "/lister": "Opgaver",
    "/fejl": "Drift",
    "/kilder": "Drift",
    "/system": "Drift",
    "/kom-i-gang": "Drift",
  }
  for (const [href, pathname, heading] of destinations) {
    const group = dropdowns[href]
    if (group) {
      const trigger = menu.getByRole("button", { name: group })
      await expect(trigger).toHaveAttribute("aria-expanded", "false")
      await trigger.click()
      await expect(trigger).toHaveAttribute("aria-expanded", "true")
    }
    await menu.locator(`a[href="${href}"]`).click()
    await expect(page).toHaveURL((url) => url.pathname === pathname && (href.includes("?") ? url.search === href.slice(href.indexOf("?")) : url.search === ""))
    await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible()
  }
})

test("old English addresses still land on the new pages", async ({ page }) => {
  await mockApi(page)
  await page.goto("/activity/queue")
  await expect(page).toHaveURL(/\/arbejde$/)
  await page.goto("/media/series")
  await expect(page).toHaveURL(/\/bibliotek\?type=serier$/)
})

test("unknown addresses show a Danish not-found page", async ({ page }) => {
  await mockApi(page)
  await page.goto("/findes-ikke")
  await expect(page.getByRole("heading", { level: 1, name: "Siden findes ikke" })).toBeVisible()
})

test("catalog rows and log open on demand and a build needs confirmation", async ({ page }) => {
  const writes = await mockApi(page)
  const reads: string[] = []
  page.on("request", (req) => {
    const url = new URL(req.url())
    if (url.pathname.startsWith("/api/v1/system/")) reads.push(url.pathname + url.search)
  })
  await page.goto("/kataloger")
  const films = page.getByRole("button", { name: /Ugens film/ })
  await expect(films).toContainText("1 titel")
  expect(reads).toContain("/api/v1/system/catalogs?summary=true")
  await expect.poll(() => reads.includes("/api/v1/system/playback?live_only=true")).toBe(true)
  expect(reads.some((url) => url.includes("/rows/"))).toBe(false)
  const filter = page.getByLabel("Søg i katalogrækker")
  await filter.fill("sport")
  await expect(films).toBeHidden()
  await filter.fill("BØRNEFILM")
  await films.click()
  await expect(page.getByText("Prøvefilmen", { exact: true })).toBeVisible()
  expect(reads).toContain("/api/v1/system/catalogs/kids/rows/films")
  await films.click()
  await films.click()
  expect(reads.filter((url) => url.includes("/rows/"))).toHaveLength(1)
  await expect(page.getByText("Prøvefilmen", { exact: true })).toBeVisible()
  await expect(page.getByText("uændret", { exact: true })).toBeHidden()
  await page.getByText("Byggelog · seneste 50 linjer").click()
  await expect(page.getByText("uændret", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "Byg nu" }).click()
  expect(writes).toEqual([])
  await page.getByRole("button", { name: "Start byggeri" }).click()
  await expect.poll(() => writes).toEqual([{ method: "POST", path: "/api/v1/system/catalogs/kids/refresh", body: null }])
})

test("paused background work is distinct from unfinished workflows", async ({ page }) => {
  const writes = await mockApi(page)
  await page.route("**/api/v1/dashboard", (route) => route.fulfill({ json: { data: {
    background_tasks_enabled: false,
    counts: { movies: 1, series: 2, active_workflows: 12, needs_attention: 0, current_files: 0, recycle_entries: 0, pending_events: 9 },
    recent_workflows: [], recent_activity: [],
  } } }))
  await page.route("**/api/v1/system/queue", (route) => route.fulfill({ json: { data: {
    background_tasks_enabled: false, due: 9, scheduled: 0, leased: 0, retrying: 0, completed_last_10m: 0, completed_last_hour: 0, by_type: [],
  } } }))
  await page.goto("/")
  await expect(page.getByText(/Du kan stadig afspille/)).toBeVisible()
  await expect(page.getByRole("link", { name: /Åbne forløb/ })).toContainText("12")
  await page.goto("/arbejde")
  await expect(page.getByText(/Opgaverne bliver i køen/)).toBeVisible()
  await page.goto("/system/koe")
  await expect(page.getByText(/Serveren gemmer opgaverne/)).toBeVisible()
  expect(writes).toEqual([])
})
