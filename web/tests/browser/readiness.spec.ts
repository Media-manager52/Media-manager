import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Klargøring shows coverage, why films are missing and the latest searches per profile", async ({ page }) => {
  await mockApi(page)
  const now = new Date().toISOString()
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [
    { profile: "main", premeasure: { started: now, finished: now, running: false, total: 73, covered: 71, from_library: 10, missing: 2, covered_tonight: 3, first_screen: { films: 20, covered: 20 }, personal: { films: 5, covered: 4 }, missing_reasons: [{ reason: "Ingen udgaver fundet hos indexerne", count: 2 }], missing_titles: [{ imdb: "tt1", name: "Sjælden film", reason: "Ingen udgaver fundet hos indexerne" }] }, searches: [] },
    { profile: "kids", premeasure: { started: now, finished: now, running: false, total: 2981, covered: 1236, from_library: 366, missing: 1745, covered_tonight: 0, first_screen: { films: 60, covered: 50 }, missing_reasons: [{ reason: "Ingen af de N udgaver tyder på dansk tale (hverken navn eller indexer)", count: 380 }], missing_titles: [] },
      searches: [{ title: "Frost", at: now, providers: [{ name: "NZBgeek", status: "Søgning gennemført", found: 12, listed: 3 }, { name: "OldBoys", status: "Udbyderens kvote er opbrugt", found: 0, listed: 0 }] }] },
  ] } }))
  await page.goto("/klargoering")
  await page.getByText("Detaljer om indexere").click()
  await expect(page.getByRole("heading", { name: "Indexer-indsigt" })).toBeVisible()
  await page.getByText("Vis målinger pr. indexer").click()
  const indexers = page.getByRole("table", { name: "Indexere" })
  await expect(indexers).toBeVisible()
  await expect(indexers).toContainText("NZBgeek")
  await expect(indexers).toContainText("25 %")
  const hints = page.getByRole("table", { name: "Navnemærker" })
  await expect(hints).toBeVisible()
  await expect(hints).toContainText("NORDiC")
  await expect(hints).toContainText("Intet dansk mærke")
  const groups = page.getByRole("table", { name: "Udgivergrupper uden dansk mærke" })
  await expect(groups).toBeVisible()
  await expect(groups).toContainText("goodgrp")
  await expect(groups).toContainText("75 %")
  const reliability = page.getByRole("table", { name: "Udgivergruppers pålidelighed" })
  await expect(reliability).toBeVisible()
  await expect(reliability).toContainText("solidgrp")
  await expect(reliability).toContainText("Foretrækkes")
  await expect(reliability).toContainText("flakygrp")
  await expect(reliability).toContainText("Nedprioriteres")
  await expect(page.getByText("Udgivergrupper uden et dansk mærke i navnet med mindst to målinger, sorteret efter hvor ofte målingen fandt dansk tale.")).toBeVisible()
  await expect(page.getByText(/mindst halvdelen af mindst to uploads/)).toHaveCount(0)
  await expect(page.getByRole("progressbar", { name: "Forsiden" })).toHaveAttribute("aria-valuenow", "100")
  await expect(page.getByRole("progressbar", { name: "Personlige titler" })).toHaveAttribute("aria-valuenow", "80")
  await expect(page.getByText("4 af 5 fra Min liste og serier I ser")).toBeVisible()
  await expect(page.getByRole("progressbar", { name: "Hele kataloget" })).toHaveAttribute("aria-valuenow", "97")
  await page.getByText(/Se manglende film/).click()
  await expect(page.getByText("Sjælden film")).toBeVisible()
  await page.getByRole("radio", { name: "Børn og Unge" }).click()
  await expect(page.getByRole("progressbar", { name: "Hele kataloget" })).toHaveAttribute("aria-valuenow", "41")
  await expect(page.getByText("Ingen af udgaverne tyder på dansk tale (hverken navn eller indexer)")).toBeVisible()
  await expect(page.getByText(/NZBgeek: 12 fundet, 3 valgbare/)).toBeVisible()
  await expect(page.getByText(/OldBoys: 0 fundet, 0 valgbare · Udbyderens kvote er opbrugt/)).toBeVisible()
})

test("Klargøring shows the live Playback Shield state", async ({ page }) => {
  await mockApi(page)
  const now = new Date().toISOString()
  const entry = (shield: { enabled: boolean; active: boolean; live_streams: number }) => ({
    profile: "main",
    shield,
    premeasure: { started: now, finished: now, running: false, total: 10, covered: 8, from_library: 1, missing: 2, covered_tonight: 0, first_screen: { films: 20, covered: 15 }, missing_reasons: [], missing_titles: [] },
    searches: [],
  })
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({ enabled: true, active: true, live_streams: 2 })] } }))
  await page.goto("/klargoering")
  await expect(page.getByText("Afspilningsskjold: aktivt, 2 ser lige nu – klargøring venter")).toBeVisible()

  await page.unroute("**/api/v1/system/streaming")
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({ enabled: true, active: false, live_streams: 0 })] } }))
  await page.reload()
  await expect(page.getByText("Afspilningsskjold: klar – ingen ser noget lige nu")).toBeVisible()

  await page.unroute("**/api/v1/system/streaming")
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({ enabled: false, active: false, live_streams: 0 })] } }))
  await page.reload()
  await expect(page.getByText("Afspilningsskjold: slået fra")).toBeVisible()
})

test("Klargøring keeps indexer tables in their own scroll regions without page overflow", async ({ page }) => {
  await mockApi(page)
  await page.goto("/klargoering")
  await expect(page.getByRole("heading", { level: 1, name: "Klargøring" })).toBeVisible()
  await expect(page.getByRole("status")).toContainText("Afspilningsskjold: klar – ingen ser noget lige nu")
  await page.getByText("Detaljer om indexere").click()
  await expect(page.getByRole("heading", { name: "Indexer-indsigt" })).toBeVisible()
  await expect(page.getByRole("heading", { name: "Indexer-ROI" })).toBeVisible()
  await page.getByText("Vis målinger pr. indexer").click()
  await page.getByText("Vis udbytte pr. indexer").click()
  for (const name of ["Indexere", "Navnemærker", "Udgivergrupper uden dansk mærke", "Udgivergruppers pålidelighed", "Indexer-ROI"]) {
    const region = page.getByRole("region", { name })
    await expect(region).toBeVisible()
    await expect(region.locator("table")).toBeVisible()
    const metrics = await region.evaluate((element) => ({
      overflowX: getComputedStyle(element).overflowX,
      tabIndex: element.tabIndex,
      right: element.getBoundingClientRect().right,
      viewport: document.documentElement.clientWidth,
    }))
    expect(metrics.overflowX, `${name} has its own horizontal scroll region`).toMatch(/auto|scroll/)
    expect(metrics.tabIndex, `${name} scroll region is keyboard reachable`).toBeGreaterThanOrEqual(0)
    expect(metrics.right, `${name} region stays inside the screen`).toBeLessThanOrEqual(metrics.viewport + 1)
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
    await expect(alert.getByRole("button", { name: "Prøv igen" })).toBeVisible()
  }
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
})

test("Klargøring shows Indexer-ROI with one plain verdict per indexer", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/system/streaming/indexer-roi", (route) => route.fulfill({ json: { data: {
    window_days: 30,
    indexers: [
      { integration_id: "newznab-1", name: "NZBgeek", kind: "newznab", enabled: true, ambiguous_name: false, verdict: "giver_meget", searches_30d: 42, api_limit: { used: 57, limit: 1000, window_seconds: 86400, from_indexer: true }, finished_uploads_30d: 5, measured_30d: 10, danish_audio_30d: 7, missing_articles_30d: 1, start_failures_30d: 2 },
      { integration_id: "oldboys-1", name: "OldBoys", kind: "oldboys", enabled: true, ambiguous_name: false, verdict: "giver_lidt", searches_30d: 8, api_limit: { used: 2, limit: 100, window_seconds: 86400, from_indexer: false }, finished_uploads_30d: 1, measured_30d: 2, danish_audio_30d: 1, missing_articles_30d: 0, start_failures_30d: 0 },
      { integration_id: "newznab-2", name: "Stille Indexer", kind: "newznab", enabled: true, ambiguous_name: false, verdict: "bruger_kun_forespoergsler", searches_30d: 9, api_limit: { used: 4, limit: 100, window_seconds: 86400, from_indexer: false }, finished_uploads_30d: 0, measured_30d: 0, danish_audio_30d: 0, missing_articles_30d: 0, start_failures_30d: 1 },
      { integration_id: "newznab-3", name: "Ny Indexer", kind: "newznab", enabled: false, ambiguous_name: false, verdict: "ingen_data", searches_30d: 0, api_limit: { used: 0, limit: 50, window_seconds: 86400, from_indexer: false }, finished_uploads_30d: 0, measured_30d: 0, danish_audio_30d: 0, missing_articles_30d: 0, start_failures_30d: 0 },
      { integration_id: "newznab-4", name: "Delt Navn", kind: "newznab", enabled: true, ambiguous_name: true, verdict: "bruger_kun_forespoergsler", searches_30d: 5, api_limit: { used: 1, limit: 100, window_seconds: 86400, from_indexer: false }, finished_uploads_30d: 0, measured_30d: 0, danish_audio_30d: 0, missing_articles_30d: 0, start_failures_30d: 0 },
    ],
  } } }))
  await page.goto("/klargoering")
  await page.getByText("Detaljer om indexere").click()
  await expect(page.getByRole("heading", { name: "Indexer-ROI" })).toBeVisible()
  await page.getByText("Vis udbytte pr. indexer").click()
  const table = page.getByRole("table", { name: "Indexer-ROI" })
  await expect(table).toBeVisible()
  const big = table.locator("tr").filter({ hasText: "NZBgeek" })
  await expect(big).toContainText("Giver meget")
  await expect(big).toContainText("42")
  await expect(big).toContainText("57 / 1.000")
  await expect(big).toContainText("7 af 10")
  await expect(big).toContainText("1 manglende artikel · 2 kunne ikke starte")
  const little = table.locator("tr").filter({ hasText: "OldBoys" })
  await expect(little).toContainText("Giver lidt")
  await expect(little).toContainText("1")
  const queries = table.locator("tr").filter({ hasText: "Stille Indexer" })
  await expect(queries).toContainText("Bruger kun forespørgsler")
  await expect(queries).toContainText("1 kunne ikke starte")
  const idle = table.locator("tr").filter({ hasText: "Ny Indexer" })
  await expect(idle).toContainText("Ingen data endnu")
  await expect(idle).toContainText("Slået fra")
  const shared = table.locator("tr").filter({ hasText: "Delt Navn" })
  await expect(shared).toContainText("Bruger kun forespørgsler")
  await expect(shared).toContainText("Navnet deles med en anden indexer, så seer- og fejltal ikke kan fordeles.")
  await expect(table.locator("tr").filter({ hasText: "NZBgeek" })).not.toContainText("Navnet deles")
})
test("Klargøring retries one missing title and shows the result in Danish", async ({ page }) => {
  const writes = await mockApi(page)
  const now = new Date().toISOString()
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [
    { profile: "main", premeasure: { started: now, finished: now, running: false, total: 10, covered: 8, from_library: 1, missing: 2, covered_tonight: 0,
      first_screen: { films: 5, covered: 5 }, missing_reasons: [{ reason: "Ingen udgaver fundet hos indexerne", count: 2 }],
      missing_titles: [
        { imdb: "tt1", name: "Sjælden film", kind: "movie", reason: "Ingen udgaver fundet hos indexerne" },
        { imdb: "tt2", name: "Manglende serie", kind: "series", season: 1, episode: 2, reason: "Ingen udgaver fundet hos indexerne" },
      ] }, searches: [] },
  ] } }))
  await page.goto("/klargoering")
  await page.getByText(/Se manglende film/).click()
  const movieRow = page.locator("li").filter({ hasText: "Sjælden film" })
  await movieRow.getByRole("button", { name: "Prøv igen" }).click()
  await expect(movieRow).toContainText("Udgaven er klargjort nu.")
  await expect.poll(() => writes.find((write) => write.path === "/api/v1/system/streaming/premeasure")?.body).toEqual({ profile: "main", imdb: "tt1", kind: "movie" })
  const seriesRow = page.locator("li").filter({ hasText: "Manglende serie" })
  await seriesRow.getByRole("button", { name: "Prøv igen" }).click()
  await expect(seriesRow).toContainText("Udgaven er klargjort nu.")
  await expect.poll(() => writes.filter((write) => write.path === "/api/v1/system/streaming/premeasure")[1]?.body).toEqual({ profile: "main", imdb: "tt2", kind: "series", season: 1, episode: 2 })

  await page.route("**/api/v1/system/streaming/premeasure", (route) => route.fulfill({ status: 409, json: { error: { code: "premeasure_busy", message: "another premeasure run is busy" } } }))
  await movieRow.getByRole("button", { name: "Prøv igen" }).click()
  await expect(movieRow).toContainText("En klargøring kører allerede. Vent lidt, og prøv igen.")
})

test("Klargøring shows the backend readiness sentence inside a missing title row", async ({ page }) => {
  await mockApi(page)
  const now = new Date().toISOString()
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [
    { profile: "main", premeasure: {
      started: now, finished: now, running: false, total: 4, covered: 2, from_library: 0, missing: 1, covered_tonight: 0,
      first_screen: { films: 2, covered: 2 },
      missing_reasons: [{ reason: "Ingen af de N udgaver tyder på dansk tale (hverken navn eller indexer)", count: 1 }],
      missing_titles: [{
        imdb: "tt1", name: "Sjælden film", kind: "movie",
        reason: "Ingen af de 4 udgaver tyder på dansk tale (hverken navn eller indexer)",
        explanation: { state: "no_danish_audio", sentence: "Ingen udgave har dansk tale ifølge målingen.", severity: "warn" },
      }],
    }, searches: [] },
  ] } }))
  await page.goto("/klargoering")
  await page.getByText(/Se manglende film/).click()
  const row = page.locator("li").filter({ hasText: "Sjælden film" })
  await expect(row).toBeVisible()
  await expect(row).toContainText("Ingen udgave har dansk tale ifølge målingen.")
})

test("Klargøring says when the next night run is and follows a saved time", async ({ page }) => {
  await mockApi(page)
  const now = new Date().toISOString()
  const entry = (next: Record<string, unknown>) => ({
    profile: "main",
    shield: { enabled: true, active: false, live_streams: 0 },
    premeasure: {
      started: now, finished: now, running: false, total: 20, covered: 8, from_library: 1, missing: 12, covered_tonight: 0,
      first_screen: { films: 5, covered: 5 }, personal: { films: 6, covered: 2 }, missing_reasons: [], missing_titles: [],
    },
    searches: [],
    next_premeasure: next,
  })
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({
    time: "02:30", day: "tonight", waiting: 12, waiting_personal: 4, deferred_by_shield: false,
  })] } }))
  await page.goto("/klargoering")
  await expect(page.getByText("Næste klargøring: kl. 02.30 i nat. 12 titler venter, heraf 4 fra Min liste.")).toBeVisible()

  // Saving a new night time under Indstillinger moves the shown line at once.
  await page.unroute("**/api/v1/system/streaming")
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({
    time: "11:00", day: "tomorrow", waiting: 12, waiting_personal: 4, deferred_by_shield: false,
  })] } }))
  await page.reload()
  await expect(page.getByText("Næste klargøring: kl. 11.00 i morgen. 12 titler venter, heraf 4 fra Min liste.")).toBeVisible()
  await expect(page.getByText(/kl\. 02\.30/)).toHaveCount(0)

  // A run held by the Playback Shield names how many are watching.
  await page.unroute("**/api/v1/system/streaming")
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [
    { ...entry({ time: "02:30", day: "tonight", waiting: 12, waiting_personal: 4, deferred_by_shield: true, deferred_streams: 1 }),
      shield: { enabled: true, active: true, live_streams: 1 } },
  ] } }))
  await page.reload()
  await expect(page.getByText("Næste klargøring: kl. 02.30 i nat. 12 titler venter, heraf 4 fra Min liste. Udsat fordi 1 ser lige nu.")).toBeVisible()
  await expect(page.getByText("Afspilningsskjold: aktivt, 1 ser lige nu – klargøring venter")).toBeVisible()

  // An empty queue says so instead of showing a count.
  await page.unroute("**/api/v1/system/streaming")
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({
    time: "02:30", day: "tonight", waiting: 0, waiting_personal: 0, deferred_by_shield: false,
  })] } }))
  await page.reload()
  await expect(page.getByText("Næste klargøring: kl. 02.30 i nat. Ingen titler venter.")).toBeVisible()
})


test("Klargøring shows the last night run card only when a run is recorded", async ({ page }) => {
  await mockApi(page)
  const now = new Date().toISOString()
  const entry = (lastRun?: Record<string, unknown>) => ({
    profile: "main",
    shield: { enabled: true, active: false, live_streams: 0 },
    premeasure: { started: now, finished: now, running: false, total: 8, covered: 5, from_library: 1, missing: 3, covered_tonight: 1, first_screen: { films: 5, covered: 5 }, missing_reasons: [], missing_titles: [] },
    searches: [],
    ...(lastRun ? { last_run: lastRun } : {}),
  })

  // Ready: four values and a plain Danish explanation.
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({ ready: 5, shield_skipped: 2, failed: 1, running: false, finished: now })] } }))
  await page.goto("/klargoering")
  await expect(page.getByRole("heading", { name: "Seneste nattekørsel" })).toBeVisible()
  const card = page.locator("section").filter({ has: page.getByRole("heading", { name: "Seneste nattekørsel" }) })
  await expect(card).toContainText("Klar nu")
  await expect(card).toContainText("5")
  await expect(card).toContainText("Sprunget over af skjoldet")
  await expect(card).toContainText("2")
  await expect(card).toContainText("Fejlede")
  await expect(card).toContainText("1")
  await expect(card).toContainText("Sidst færdig")
  await expect(card).toContainText("5 titler er klar nu. 2 titler blev sprunget over, fordi afspilningsskjoldet var aktivt. 1 titel fejlede.")

  // Empty: no recorded run renders nothing.
  await page.unroute("**/api/v1/system/streaming")
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry()] } }))
  await page.reload()
  await expect(page.getByRole("heading", { name: "Seneste nattekørsel" })).toHaveCount(0)

  // Busy: a running run shows what it has reached so far.
  await page.unroute("**/api/v1/system/streaming")
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [entry({ ready: 3, shield_skipped: 0, failed: 0, running: true })] } }))
  await page.reload()
  await expect(page.getByRole("heading", { name: "Seneste nattekørsel" })).toBeVisible()
  const busy = page.locator("section").filter({ has: page.getByRole("heading", { name: "Seneste nattekørsel" }) })
  await expect(busy).toContainText("Nattekørslen kører lige nu.")
  await expect(busy).toContainText("Kører lige nu")
})
