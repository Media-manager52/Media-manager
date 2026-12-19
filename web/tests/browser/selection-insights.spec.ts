import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Klargøring adskiller grabs, skøn og målinger for den valgte profil", async ({ page }) => {
  await mockApi(page)
  const at = new Date().toISOString()
  const selection = {
    samples: 620, attempts: 13, grabs: 8, unknown_cost: 0, covered: 5, open_attempts: 4, open_grabs: 2, open_unknown: 0,
    compared: 10, correct: 7, explored: 3, found: 1, explore_limit: 26,
    history: [{ at, covered: 23, total: 25, opened: 4, ready: 3 }],
    indexers: [{ name: "Kilde A", claims: 10, confirmed: 9 }],
    recent: [{ at, title: "Testfilm", attempts: [{ release: "Film.2019.1080p-G", indexer: "Kilde A",
      comparison: { previous: "Film.2019.720p-F", proposed: "Film.2019.1080p-G", chance: 90 },
      forecast: { audio: 72, readable: 98, compatible: 92, matches: 12, reason: "Dansk navnetag" },
      result: "Dansk tale", grab: true }], skipped: [{ release: "Film.2019.720p-F", reason: "En brugbar udgave blev fundet først" }] }],
  }
  await page.route("**/api/v1/system/streaming", route => route.fulfill({ json: { data: [
    { profile: "main", searches: [] }, { profile: "kids", searches: [], selection },
  ] } }))
  await page.goto("/klargoering")
  await page.getByText("Børn og Unge", { exact: true }).first().click()
  const section = page.getByRole("region", { name: "Udbytte af klargøring" })
  await expect(section).toContainText("62,5")
  await expect(section).toContainText("7 af 10")
  await section.getByText("Dækning over tid").click()
  await expect(section.getByRole("table")).toContainText("23 af 25")
  await section.getByText("Seneste valg og fravalg").click()
  await expect(section.getByText(/Skøn for dansk tale 72 %/)).toBeVisible()
  await expect(section.getByText(/90 % chance for dette valg/)).toBeVisible()
  await section.getByText("Fravalgte udgaver").click()
  await expect(section.getByText(/En brugbar udgave blev fundet først/)).toBeVisible()
  await page.getByText("Voksen", { exact: true }).first().click()
  await expect(section).toHaveCount(0)
})
