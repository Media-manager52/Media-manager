import AxeBuilder from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

const pages: Array<[string, string]> = [
  ["/", "Oversigt"],
  ["/afspilning", "Afspilning"],
  ["/klargoering", "Klargøring"],
  ["/fejlrapporter", "Fejlrapporter"],
  ["/bibliotek", "Bibliotek"],
  ["/bibliotek/mangler", "Find manglende"],
  ["/bibliotek/mangler?vis=aeldre", "Find manglende"],
  ["/bibliotek/mangler?vis=film", "Find manglende"],
  [`/bibliotek/${ids.movie}`, "Testfilmen"],
  [`/bibliotek/${ids.series}`, "Testserien"],
  ["/tilfoej", "Tilføj film eller serie"],
  ["/anmodninger", "Anmodninger"],
  ["/arbejde", "Arbejde"],
  ["/arbejde?vis=handling", "Arbejde"],
  [`/arbejde/${ids.attention}`, "Testfilmen · Film"],
  ["/kalender", "Kalender"],
  ["/kilder", "Kilder"],
  ["/lister", "Lister"],
  ["/kataloger", "Kataloger"],
  ["/kataloger/studie", "Katalogstudie"],
  ["/kataloger/samlinger", "Samlinger"],
  ["/handling", "Kræver handling"],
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
  ["/system/log", "System"],
  ["/system/papirkurv", "System"],
  ["/bibliotek/filer", "Filer"],
  ["/bibliotek/samlinger", "Titelsamlinger"],
  ["/fejl", "Fejllog"],
]

const now = new Date()
const recent = new Date(now.getTime() - 30 * 60_000).toISOString()
const started = new Date(now.getTime() - 90 * 60_000).toISOString()

const liveSession = {
  id: "kids|Liv|usenet/1", viewer_id: "liv", viewer: "Liv", profile: "kids", kind: "series", title: "Testserien", year: 2020, season: 1, episode: 2,
  release: "Testserien.S01E02.1080p.WEB-DL", source: "Usenet", quality: "1080p", size_bytes: 2_000_000_000, position_bytes: 900_000_000,
  duration_seconds: 3600, bytes_sent: 900_000_000, bits_per_second: 8_000_000, ttfb_ms: 900, state: "playing", device: "Android", address: "203.0.113.5",
  started_at: started, last_activity: now.toISOString(),
}

const finishedSession = { ...liveSession, id: "kids|Liv|history/2", state: "stopped", ended_at: recent, last_activity: recent }

const openTicket = {
  id: "ticket-1", viewer: "Liv", profile: "kids", title: "Testserien", imdb: "tt100", kind: "series", season: 1, episode: 2,
  category: "danish_audio", message: "Der er ingen dansk tale i afsnittet.", status: "open", reply: "", created_at: now.toISOString(),
  telemetry: { release: "Testserien.S01E02.1080p.WEB-DL", source: "Usenet", indexer: "TestIndexer {DK}", quality: "1080p", device: "Android", ttfb_ms: 1200, size_bytes: 2_000_000_000, duration_seconds: 3600, position_bytes: 500_000_000 },
  actions: [{ id: "action-1", kind: "ban_release", status: "applied", release: "Testserien.S01E02.1080p.WEB-DL", detail: "Skjult i Nuvio for denne titel.", created_at: now.toISOString() }],
}

/** Reports controls smaller than 40x40, ignoring inline links that sit in a sentence. */
async function smallTargets(page: Page, rootSelector = "body"): Promise<string[]> {
  return await page.evaluate((root) => {
    const container = document.querySelector(root) ?? document.body
    const selector = 'a[href], button, input, select, textarea, summary, [role="button"], [role="radio"], [role="tab"], [role="switch"], [role="menuitem"]'
    const found = new Set<string>()
    for (const node of Array.from(container.querySelectorAll<HTMLElement>(selector))) {
      if (node.closest(".sr-only") || node.closest('[aria-hidden="true"]')) continue
      const style = getComputedStyle(node)
      if (style.display === "none" || style.visibility === "hidden" || style.pointerEvents === "none" || node.getClientRects().length === 0) continue
      if (node.tagName === "A" && node.closest("p") && style.display === "inline") continue
      const target = node.matches('input[type="checkbox"], input[type="radio"]') ? node.closest("label") ?? node : node
      const rect = target.getBoundingClientRect()
      if (rect.width === 0 || rect.height === 0) continue
      if (rect.width < 39.5 || rect.height < 39.5) {
        const name = (node.getAttribute("aria-label") || node.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40)
        found.add(`${node.tagName.toLowerCase()} "${name}" ${Math.round(rect.width)}x${Math.round(rect.height)}`)
      }
    }
    return [...found]
  }, rootSelector)
}

async function expectLayout(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
  expect(await smallTargets(page), "tap targets are at least 40x40").toEqual([])
  const tableProblems = await page.evaluate(() => {
    const problems: string[] = []
    for (const table of Array.from(document.querySelectorAll("table"))) {
      let region: HTMLElement | null = table.parentElement
      while (region && region !== document.body) {
        const overflowX = getComputedStyle(region).overflowX
        if (overflowX === "auto" || overflowX === "scroll") break
        region = region.parentElement
      }
      const name = table.getAttribute("aria-label") || table.closest("section")?.getAttribute("aria-label") || "table"
      if (!region) { problems.push(`${name} has no scrollable region`); continue }
      if (region.getAttribute("role") !== "region" || region.tabIndex < 0) problems.push(`${name} scroll region is not keyboard reachable`)
      if (region.getBoundingClientRect().right > document.documentElement.clientWidth + 1) problems.push(`${name} scroll region extends past the screen`)
    }
    return problems
  })
  expect(tableProblems, "tables scroll inside their own region").toEqual([])
}

async function expectVisibleDarkContrast(page: Page, include?: string) {
  let builder = new AxeBuilder({ page }).withRules(["color-contrast"])
  if (include) builder = builder.include(include)
  const results = await builder.analyze()
  const problems = results.violations.flatMap((violation) => violation.nodes.map((node) => `${node.target.join(" ")}: ${node.failureSummary ?? violation.help}`))
  expect(problems, "dark theme contrast passes axe").toEqual([])
}

async function finishTransitions(page: Page) {
  await page.evaluate(async () => {
    await new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
    await Promise.all(document.getAnimations().filter((animation) => animation instanceof CSSTransition).map((animation) => animation.finished.catch(() => undefined)))
  })
}

async function switchToDark(page: Page) {
  await page.emulateMedia({ colorScheme: "dark" })
  await finishTransitions(page)
}

for (const [path, heading] of pages) {
  test(`${path} fits the screen, has reachable targets and readable dark contrast`, async ({ page }) => {
    const errors: string[] = []
    page.on("pageerror", (error) => errors.push(error.message))
    await mockApi(page)
    await page.goto(path)
    await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible()
    await page.waitForLoadState("networkidle")
    expect(errors).toEqual([])
    await expectLayout(page)
    await switchToDark(page)
    await expectVisibleDarkContrast(page)
  })
}

test("short, year-less media titles keep usable tap targets on every title link", async ({ page }) => {
  await mockApi(page, { shortTitles: true })
  await page.route("**/api/v1/blocklist**", (route) => route.fulfill({ json: { data: [{
    id: "block-1", scope: "native_release", media_id: ids.movie, media_title: "Up", release_title: "Up.1080p.WEB-DL",
    reason: "Mangler dansk tale", created_at: now.toISOString(), created_by: "owner",
  }] } }))
  await page.route("**/api/v1/files**", (route) => route.fulfill({ json: { data: [{
    id: "file-1", media_id: ids.movie, media_kind: "movie", title: "Up", root_name: "Film", root_id: ids.root,
    edition: "standard", destination_relative: "Up/Up.mkv", source_relative: "Up/Up.mkv", plex_visible_target: "/media/Movies/Up/Up.mkv",
    state: "current", generation: 1, plex_confirmed: true, variant: "default", origin: "altmount", quality_profile: "Movie Danish Subs",
    quality_evidence_state: "media_info", quality_evidence: {},
  }] } }))
  await page.route("**/api/v1/repairs**", (route) => route.fulfill({ json: { data: [{
    id: "repair-1", altmount_file_path: "/mnt/altmount/Up/Up.mkv", media_id: ids.movie, title: "Up", variant: "default",
    broken_release_title: "Up.1080p.WEB-DL", reason: "missing_danish_audio", state: "open", detail: "", created_at: now.toISOString(),
  }] } }))
  await page.route("**/api/v1/activity**", (route) => route.fulfill({ json: { data: [{
    id: "activity-1", kind: "audit", actor: "owner", action: "workflow.search_requested", aggregate_type: "media", aggregate_id: ids.movie,
    detail: {}, occurred_at: now.toISOString(), media_id: ids.movie, title: "Up", variant: "default",
  }] } }))
  await page.route("**/api/v1/collections**", (route) => route.fulfill({ json: { data: [{
    id: "collection-1", name: "Favoritter", description: "", created_at: now.toISOString(), updated_at: now.toISOString(),
    members: [{ id: ids.movie, kind: "movie", title: "Up", identities: [], metadata: {} }],
  }] } }))

  const shortTitlePages: Array<{ path: string; prepare?: () => Promise<void> }> = [
    { path: "/anmodninger" },
    { path: "/handling" },
    { path: "/bibliotek/mangler?vis=film" },
    { path: "/system/altmount" },
    { path: "/fejl" },
    { path: `/arbejde/${ids.attention}` },
    { path: "/lister", prepare: async () => { await page.getByRole("button", { name: "Vis titler" }).click() } },
    { path: "/kilder" },
    { path: "/bibliotek/filer" },
    { path: "/system/reparationer" },
    { path: "/system/aktivitet" },
    { path: "/bibliotek/samlinger" },
  ]
  for (const entry of shortTitlePages) {
    await page.goto(entry.path)
    await page.waitForLoadState("networkidle")
    await entry.prepare?.()
    const link = page.getByRole("link", { name: "Up", exact: true }).first()
    await expect(link, `${entry.path} shows a short-title link`).toBeVisible()
    const box = await link.boundingBox()
    expect(box, `${entry.path} title link is measurable`).not.toBeNull()
    expect(box!.width, `${entry.path} title target width`).toBeGreaterThanOrEqual(39.5)
    expect(box!.height, `${entry.path} title target height`).toBeGreaterThanOrEqual(39.5)
    await expectLayout(page)
  }
})

test("the mobile menu fits, scrolls, navigates and is readable in the dark theme", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [liveSession], history: [] } } }))
  await page.goto("/")
  await page.waitForLoadState("networkidle")

  await page.getByRole("button", { name: "Åbn menu" }).click()
  const dialog = page.getByRole("dialog", { name: "Menu" })
  await expect(dialog).toBeVisible()
  const viewport = page.viewportSize()!
  const box = await dialog.boundingBox()
  expect(box).not.toBeNull()
  expect(box!.x).toBeGreaterThanOrEqual(0)
  expect(box!.x + box!.width).toBeLessThanOrEqual(viewport.width + 1)
  expect(box!.y).toBeGreaterThanOrEqual(0)
  expect(box!.y + box!.height).toBeLessThanOrEqual(viewport.height + 1)
  expect(await smallTargets(page, '[role="dialog"]'), "menu targets are at least 40x40").toEqual([])
  expect(await dialog.getByRole("link").count()).toBeGreaterThan(8)

  await dialog.getByRole("radio", { name: "Mørkt tema" }).click()
  await expect(dialog.getByRole("radio", { name: "Mørkt tema" })).toHaveAttribute("aria-checked", "true")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark")
  await finishTransitions(page)
  await expectVisibleDarkContrast(page, '[role="dialog"]')
  await expectVisibleDarkContrast(page)

  await dialog.getByRole("link", { name: "Indstillinger" }).click()
  await expect(page).toHaveURL(/\/indstillinger\/profiler$/)
  await expect(dialog).toBeHidden()

  await page.getByRole("button", { name: "Åbn menu" }).click()
  await expect(page.getByRole("dialog", { name: "Menu" })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog", { name: "Menu" })).toBeHidden()

  await expect(page.getByRole("navigation", { name: "Genveje" })).toHaveCount(0)
  await page.getByRole("button", { name: "Åbn menu" }).click()
  const panel = page.getByRole("dialog", { name: "Menu" })
  await expect(panel).toBeVisible()
  for (const group of ["Bibliotek", "Opgaver", "Drift"]) await expect(panel.getByText(group, { exact: true })).toBeVisible()
  await panel.getByRole("link", { name: /^Serier/ }).click()
  await expect(page).toHaveURL(/\/bibliotek\?type=serier$/)
  await expect(panel).toBeHidden()
})

test("the streaming-only menu shows a readable live badge in the dark theme", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [liveSession], history: [] } } }))
  await page.goto("/")
  await expect(page.getByRole("heading", { level: 1, name: "Oversigt" })).toBeVisible()
  await page.waitForLoadState("networkidle")
  await switchToDark(page)
  await expect(page.getByRole("navigation", { name: "Genveje" })).toHaveCount(0)
  await page.getByRole("button", { name: "Åbn menu" }).click()
  const dialog = page.getByRole("dialog", { name: "Menu" })
  await expect(dialog.getByRole("link", { name: /^Afspilning/ })).toBeVisible()
  await expect(dialog.getByText("Bibliotek", { exact: true })).toHaveCount(0)
  await expect(dialog.getByText("Opgaver", { exact: true })).toHaveCount(0)
  await expect(dialog.getByRole("link", { name: "Indstillinger" })).toBeVisible()
  expect(await smallTargets(page, '[role="dialog"]'), "menu targets are at least 40x40").toEqual([])
  await expectLayout(page)
  await expectVisibleDarkContrast(page)
})

test("Oversigt at phone size shows live activity and tappable shortcuts", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [liveSession], history: [finishedSession] } } }))
  await page.goto("/")
  await expect(page.getByRole("heading", { level: 1, name: "Oversigt" })).toBeVisible()
  await expect(page.getByRole("heading", { name: "1 ser lige nu" })).toBeVisible()
  await expect(page.getByRole("link", { name: "1 ser lige nu" })).toBeVisible()
  await page.waitForLoadState("networkidle")
  await expectLayout(page)
  await page.getByRole("button", { name: "Luk nyheder" }).click()
  await expect(page.getByRole("heading", { name: "Nyt i Media Manager" })).toHaveCount(0)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
  const serious = (await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()).violations.filter((v) => v.impact === "serious" || v.impact === "critical")
  expect(serious).toEqual([])
})

test("Afspilning at phone size keeps its tables inside scroll regions", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [liveSession], history: [finishedSession, { ...finishedSession, id: "kids|Liv|history/3", title: "Frost" }] } } }))
  await page.goto("/afspilning")
  await expect(page.getByRole("heading", { level: 1, name: "Afspilning" })).toBeVisible()
  await expect(page.getByRole("article", { name: "Liv ser Testserien" })).toBeVisible()
  await expect(page.getByRole("list", { name: "Seneste afspilninger" })).toBeVisible()
  await page.waitForLoadState("networkidle")
  await expectLayout(page)

  const screenTime = page.getByRole("region", { name: "Skærmtid pr. barn" })
  await expect(screenTime).toBeVisible()
  const screenTimeBox = await screenTime.evaluate((element) => ({ client: element.clientWidth, scroll: element.scrollWidth }))
  if (screenTimeBox.scroll > screenTimeBox.client) {
    const moved = await screenTime.evaluate((element) => { element.scrollLeft = 80; return element.scrollLeft })
    expect(moved).toBeGreaterThan(0)
  }
  if ((page.viewportSize()?.width ?? 0) <= 390) expect(screenTimeBox.scroll).toBeGreaterThan(screenTimeBox.client)

  await page.getByText("Vis som tabel").click()
  const daily = page.getByRole("region", { name: "Afspilninger pr. dag" })
  await expect(daily).toBeVisible()
  await page.getByRole("radio", { name: "24 t" }).click()
  await expect(page.getByRole("radio", { name: "24 t" })).toHaveAttribute("aria-checked", "true")
  await expectLayout(page)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
})

test("Klargøring at phone size shows tables that scroll in place", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [{
    profile: "main", shield: { enabled: true, active: true, live_streams: 1 },
    premeasure: {
      started: now.toISOString(), finished: now.toISOString(), running: false, total: 120, covered: 84, from_library: 50, missing: 36, covered_tonight: 9,
      first_screen: { films: 24, covered: 20 },
      missing_reasons: [{ reason: "Ingen dansk udgave fundet", count: 20 }, { reason: "Kun udenlandske udgaver", count: 16 }],
      missing_titles: Array.from({ length: 8 }, (_, index) => ({ imdb: `tt${1000 + index}`, name: `Manglende film ${index + 1} med en lang titel`, reason: "Ingen dansk udgave fundet" })),
    },
    searches: [{ title: "Testserien", episode: "S01E02", at: now.toISOString(), providers: [{ name: "TestIndexer", status: "Søgning gennemført", found: 3, listed: 2 }] }],
  }] } }))
  await page.goto("/klargoering")
  await expect(page.getByRole("heading", { level: 1, name: "Klargøring" })).toBeVisible()
  await expect(page.getByText("Se manglende film")).toBeVisible()
  await page.getByText("Detaljer om indexere").click()
  await page.getByText("Vis målinger pr. indexer").click()
  await page.getByText("Vis udbytte pr. indexer").click()
  await expect(page.getByRole("table")).toHaveCount(5)
  await page.waitForLoadState("networkidle")
  await expectLayout(page)
  await page.getByText(/Se manglende film/).click()
  await expect(page.getByText("Manglende film 8 med en lang titel")).toBeVisible()
  await expectLayout(page)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
})

test("Klargøring at 390x844 scrolls each indexer table in its own region and shows the shield", async ({ page }) => {
  await mockApi(page)
  const longName = "UtroligtLangtIndexerNavnUdenMellemrumSomTvingerTabellenTilAtRulle"
  await page.route("**/api/v1/system/streaming/insights", (route) => route.fulfill({ json: { data: {
    indexers: [{ integration_id: "newznab-1", name: longName, measured: 10, danish_audio: 5, danish_subtitles: 4 }],
    hints: [{ hint: longName, measured: 10, danish_audio: 5, danish_subtitles: 4 }],
    groups: [{ name: longName, measured: 10, danish_audio: 5 }],
  } } }))
  await page.route("**/api/v1/system/streaming/indexer-roi", (route) => route.fulfill({ json: { data: {
    window_days: 30,
    indexers: [{ integration_id: "newznab-1", name: longName, kind: "newznab", enabled: true, ambiguous_name: false, verdict: "giver_meget", searches_30d: 42, api_limit: { used: 57, limit: 1000, window_seconds: 86400, from_indexer: true }, finished_uploads_30d: 5, measured_30d: 10, danish_audio_30d: 7, missing_articles_30d: 1, start_failures_30d: 2 }],
  } } }))
  await page.goto("/klargoering")
  await expect(page.getByRole("heading", { level: 1, name: "Klargøring" })).toBeVisible()
  await expect(page.getByRole("status")).toContainText("Afspilningsskjold: klar – ingen ser noget lige nu")
  await page.getByText("Detaljer om indexere").click()
  await page.getByText("Vis målinger pr. indexer").click()
  await page.getByText("Vis udbytte pr. indexer").click()
  for (const name of ["Indexere", "Navnemærker", "Udgivergrupper uden dansk mærke", "Indexer-ROI"]) {
    const region = page.getByRole("region", { name })
    await expect(region).toBeVisible()
    const metrics = await region.evaluate((element) => ({
      overflowX: getComputedStyle(element).overflowX,
      tabIndex: element.tabIndex,
      clientWidth: element.clientWidth,
      scrollWidth: element.scrollWidth,
      right: element.getBoundingClientRect().right,
      viewport: document.documentElement.clientWidth,
    }))
    expect(metrics.overflowX, `${name} has its own horizontal scroll region`).toBe("auto")
    expect(metrics.tabIndex, `${name} scroll region is keyboard reachable`).toBeGreaterThanOrEqual(0)
    expect(metrics.scrollWidth, `${name} overflows its region at 390px`).toBeGreaterThan(metrics.clientWidth)
    expect(metrics.right, `${name} region stays inside the screen`).toBeLessThanOrEqual(metrics.viewport + 1)
    const moved = await region.evaluate((element) => { element.scrollLeft = 80; return element.scrollLeft })
    expect(moved, `${name} scrolls in place`).toBeGreaterThan(0)
  }
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
})

test("Klargøring shows a Danish message when its API calls fail", async ({ page }) => {
  await mockApi(page)
  await page.route(/\/api\/v1\/system\/streaming(\/insights|\/indexer-roi)?$/, (route) =>
    route.fulfill({ status: 503, json: { error: { code: "database_error", message: "database unavailable" } } }))
  await page.goto("/klargoering")
  await page.getByText("Detaljer om indexere").click()
  const alerts = page.getByRole("alert")
  await expect(alerts).toHaveCount(3)
  for (const alert of await alerts.all()) {
    await expect(alert).toContainText("Kunne ikke hente data")
    await expect(alert).toContainText("Media Manager kunne ikke læse eller gemme i databasen. Prøv igen om lidt.")
    await expect(alert).not.toContainText("database unavailable")
  }
  await expect(page.getByRole("button", { name: "Prøv igen" })).toHaveCount(3)
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
})

test("Fejlrapporter at phone size keeps long tickets and actions usable", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [openTicket] } }))
  await page.route("**/api/v1/streaming/release-bans**", (route) => route.fulfill({ json: { data: [{ key: "ban-1", release: openTicket.telemetry.release, reason: "Fejlrapport: Mangler dansk tale", scope: { kind: "series", imdb: "tt100", title: "Testserien" }, created_at: now.toISOString() }] } }))
  await page.goto("/fejlrapporter")
  await expect(page.getByRole("heading", { level: 1, name: "Fejlrapporter" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Marker som løst" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Fjern spærring af Testserien.S01E02.1080p.WEB-DL" })).toBeVisible()
  await expect(page.getByRole("button", { name: /Fortryd automatisk handling/ })).toBeVisible()
  await page.waitForLoadState("networkidle")
  await expectLayout(page)
  await page.getByRole("radio", { name: "Løste" }).click()
  await expect(page.getByRole("radio", { name: "Løste" })).toHaveAttribute("aria-checked", "true")
  await expectLayout(page)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
})

test("Bibliotek at phone size keeps filters and missing-title links usable", async ({ page }) => {
  await mockApi(page)
  await page.goto("/bibliotek")
  await expect(page.getByRole("heading", { level: 1, name: "Bibliotek" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Se hvad der mangler" })).toBeVisible()
  await page.waitForLoadState("networkidle")
  await expectLayout(page)
  await page.getByRole("radio", { name: /Mangler noget/ }).click()
  await expect(page).toHaveURL(/status=mangler/)
  await expectLayout(page)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
})

test("Tilføj at phone size lets the owner search and add without tiny targets", async ({ page }) => {
  await mockApi(page)
  await page.goto("/tilfoej")
  await expect(page.getByRole("heading", { level: 1, name: "Tilføj film eller serie" })).toBeVisible()
  await page.getByLabel("Titel").fill("Nyfilmen")
  await page.getByRole("button", { name: "Søg", exact: true }).click()
  await page.getByRole("button", { name: /Nyfilmen/ }).click()
  await expect(page.getByRole("heading", { name: "Nyfilmen (2025)" })).toBeVisible()
  await expect(page.getByLabel("Begynd at søge med det samme")).toBeVisible()
  await expectLayout(page)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
})

test("Indstillinger/Stremio at phone size keeps people, switches and tabs usable", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/settings/stremio/viewers", (route) => route.fulfill({ json: { data: [
    { name: "Mor", profile: "main", device: "hd", dolby_vision: "no", max_concurrent_streams: 2, manifest_url: "https://stremio.example.test/v/mor/manifest.json", portal_url: "https://stremio.example.test/min-side/mor", created_at: now.toISOString() },
    { name: "Liv", profile: "kids", device: "mobile", dolby_vision: "", language: "danish_audio", max_concurrent_streams: 2, manifest_url: "https://stremio.example.test/v/liv/manifest.json", portal_url: "https://stremio.example.test/min-side/liv", created_at: now.toISOString(), expires_at: "2027-01-01T00:00:00Z" },
  ] } }))
  await page.goto("/indstillinger/stremio")
  await expect(page.getByRole("heading", { level: 1, name: "Indstillinger" })).toBeVisible()
  await expect(page.getByRole("heading", { name: "Personer" })).toBeVisible()
  await page.getByRole("button", { name: "Indstillinger for Liv" }).click()
  await expect(page.getByLabel("Samtidige streams for Liv")).toBeVisible()
  await expect(page.getByLabel("Enhed for Liv")).toHaveCount(0)
  await expect(page.getByLabel("Kan Livs tv vise Dolby Vision?")).toHaveCount(0)
  await expect(page.getByRole("link", { name: "Min side for Liv" })).toHaveAttribute("href", "https://stremio.example.test/min-side/liv")
  await page.waitForLoadState("networkidle")
  const tabs = page.getByRole("navigation", { name: "Indstillinger" })
  await expect(tabs.getByRole("link", { name: "Stremio og Nuvio" })).toBeVisible()
  await expectLayout(page)
  await page.getByRole("button", { name: "Vis Livs adresse" }).click()
  await expect(page.getByLabel("Livs personlige adresse")).toBeVisible()
  await page.getByRole("switch", { name: "Afspilningsskjold" }).click()
  await expect(page.getByRole("switch", { name: "Afspilningsskjold" })).toHaveAttribute("aria-checked", "false")
  await expectLayout(page)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
})

test("Katalogstudie at phone size keeps ordering buttons, rows and checkboxes usable", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/system/catalogs/main/config", (route) => route.fulfill({ json: { data: {
    profile: "main", follows_builtin: false,
    config: { libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære", enabled: true }, { id: "b", name: "En meget lang række med en lang titel", enabled: false }] }] },
    versions: [{ id: "v1", note: "Første ændring med en ret lang note", created_at: now.toISOString() }],
  } } }))
  await page.goto("/kataloger/studie")
  await expect(page.getByRole("heading", { level: 1, name: "Katalogstudie" })).toBeVisible()
  await expect(page.getByLabel("Navn på rækken Populære")).toBeVisible()
  await expect(page.getByRole("link", { name: "Tilbage til Kataloger" })).toBeVisible()
  await page.waitForLoadState("networkidle")
  await expectLayout(page)
  const firstRow = page.locator("li").filter({ has: page.getByLabel("Navn på rækken Populære") })
  await firstRow.getByText("På forsiden").click()
  await expect(firstRow.getByLabel("På forsiden")).toBeChecked()
  await expect(page.getByRole("button", { name: "Flyt Film ned" })).toBeDisabled()
  await expect(page.getByRole("button", { name: "Flyt rækken Populære ned" })).toBeEnabled()
  await expectLayout(page)
  await switchToDark(page)
  await expectVisibleDarkContrast(page)
})
