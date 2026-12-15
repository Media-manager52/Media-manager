import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Klargøring shows coverage, why films are missing and the latest searches per profile", async ({ page }) => {
  await mockApi(page)
  const now = new Date().toISOString()
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [
    { profile: "main", premeasure: { started: now, finished: now, running: false, total: 73, covered: 71, from_library: 10, missing: 2, covered_tonight: 3, first_screen: { films: 20, covered: 20 }, missing_reasons: [{ reason: "Ingen udgaver fundet hos indexerne", count: 2 }], missing_titles: [{ imdb: "tt1", name: "Sjælden film", reason: "Ingen udgaver fundet hos indexerne" }] }, searches: [] },
    { profile: "kids", premeasure: { started: now, finished: now, running: false, total: 2981, covered: 1236, from_library: 366, missing: 1745, covered_tonight: 0, first_screen: { films: 60, covered: 50 }, missing_reasons: [{ reason: "Ingen af de N udgaver tyder på dansk tale (hverken navn eller indexer)", count: 380 }], missing_titles: [] },
      searches: [{ title: "Frost", at: now, providers: [{ name: "NZBgeek", status: "Søgning gennemført", found: 12, listed: 3 }, { name: "OldBoys", status: "Udbyderens kvote er opbrugt", found: 0, listed: 0 }] }] },
  ] } }))
  await page.goto("/klargoering")
  await expect(page.getByRole("heading", { name: "Indexer-indsigt" })).toBeVisible()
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
  await expect(page.getByText("Udgivergrupper uden et dansk mærke i navnet med mindst to målinger, sorteret efter hvor ofte målingen fandt dansk tale.")).toBeVisible()
  await expect(page.getByText(/mindst halvdelen af mindst to uploads/)).toHaveCount(0)
  await expect(page.getByRole("progressbar", { name: "Forsiden" })).toHaveAttribute("aria-valuenow", "100")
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
