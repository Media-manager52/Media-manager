import { expect, test } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

test.beforeEach(async ({ page }) => {
  await page.route("**/*", (route) => new URL(route.request().url()).hostname === "127.0.0.1" ? route.fallback() : route.abort())
})

const file = (id: string, title: string, sizeMB: number, modified: string) => ({
  id, media_id: ids.movie, media_kind: "movie", title, year: 2024, root_name: "Film", destination_relative: `${title}.mkv`,
  source_relative: `${title}.mkv`, plex_visible_target: `/plex/${title}.mkv`, state: "plex_confirmed", generation: 1,
  plex_confirmed: true, variant: "default", origin: "altmount", quality_profile: "Dansk",
  quality_evidence_state: "unassessed", quality_evidence: {}, source_size_bytes: sizeMB * 1024 ** 2, source_modified_at: modified,
})

test("files can be sorted and show the total size", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/files*", (route) => route.fulfill({ json: { data: [
    file("c", "Charlie", 5, "2026-03-01T12:00:00Z"),
    file("a", "Alpha", 1, "2026-01-01T12:00:00Z"),
    file("b", "Bravo", 4, "2026-02-01T12:00:00Z"),
  ] } }))
  await page.goto("/bibliotek/filer")
  const titles = page.locator('ul[aria-label="Filer"] li a')
  await expect(page.getByText("Samlet størrelse for de viste filer:")).toContainText("10 MB")
  // Default is newest date first.
  await expect(titles).toHaveText(["Charlie (2024)", "Bravo (2024)", "Alpha (2024)"])
  await page.getByRole("radio", { name: "Navn" }).click()
  await expect(titles).toHaveText(["Alpha (2024)", "Bravo (2024)", "Charlie (2024)"])
  await page.getByRole("radio", { name: "Størrelse" }).click()
  await expect(titles).toHaveText(["Charlie (2024)", "Bravo (2024)", "Alpha (2024)"])
  await page.getByRole("button", { name: "Sorteringsretning" }).click()
  await expect(titles).toHaveText(["Alpha (2024)", "Bravo (2024)", "Charlie (2024)"])
  await page.getByRole("radio", { name: "Dato" }).click()
  await expect(titles).toHaveText(["Charlie (2024)", "Bravo (2024)", "Alpha (2024)"])
})
