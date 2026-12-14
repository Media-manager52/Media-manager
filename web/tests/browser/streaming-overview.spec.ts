import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("with the Plex module off the overview is about streaming", async ({ page }) => {
  await mockApi(page)
  const now = Date.now()
  const session = (id: string, title: string, viewer: string, hoursAgo: number, extra = {}) => ({
    id, viewer, profile: "main", kind: "movie", title, source: "Usenet", position_bytes: 10, size_bytes: 100, bytes_sent: 10, bits_per_second: 0, state: "stopped",
    started_at: new Date(now - hoursAgo * 3_600_000).toISOString(), last_activity: new Date(now - hoursAgo * 3_600_000 + 1_800_000).toISOString(), ...extra,
  })
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [], history: [
    session("a", "Frost", "Liv", 1), session("b", "Frost", "Far", 30, { failure_code: "dead_release" }),
  ] } } }))
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [{ profile: "main", premeasure: { started: new Date().toISOString(), running: false, total: 10, covered: 8, from_library: 1, missing: 2, covered_tonight: 0, first_screen: { films: 20, covered: 15 }, missing_reasons: [], missing_titles: [] }, searches: [] }] } }))
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [{ id: "t", viewer: "Liv", profile: "kids", title: "Frost", category: "other", message: "", telemetry: {}, status: "open", reply: "", created_at: new Date().toISOString() }] } }))
  await page.goto("/")
  await expect(page.getByRole("heading", { name: "Oversigt" })).toBeVisible()
  await expect(page.getByRole("link", { name: /Klar på forsiden 75 %/ })).toBeVisible()
  await expect(page.getByRole("link", { name: /Fejlrapporter 1/ }).first()).toBeVisible()
  await expect(page.getByText("Problem: Afspilningen fejlede")).toBeVisible()
  await expect(page.getByRole("link", { name: "Tilføj titel" })).toHaveCount(0)
})
