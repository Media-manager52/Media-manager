import { expect, test, type Route } from "@playwright/test"

import { mockApi } from "./mock-api"

const now = new Date().toISOString()

test("Status gives one plain-Danish overview and retires old Plex events only after confirmation", async ({ page }) => {
  const writes = await mockApi(page)
  let staleTotal = 12074
  await page.route("**/api/v1/indexers", (route) => route.fulfill({ json: { data: [
    { id: "i1", name: "NZBgeek {DK}", kind: "newznab", enabled: true, commissioned: true, budget: { query_limit: 1000, grab_limit: 100, background_query_limit: 200, minimum_interval_ms: 3000, window_seconds: 86400, source: "owner_stated" }, usage: { queries_used: 0, queries_remaining: 1000, background_queries_remaining: 200, grabs_used: 0, grabs_remaining: 100 }, pacing: { consecutive_failures: 0, last_outcome: "success", last_outcome_at: now } },
    { id: "i2", name: "treasure-maps {DK}", kind: "newznab", enabled: false, commissioned: true, budget: { query_limit: 20000, grab_limit: 400, background_query_limit: 12000, minimum_interval_ms: 3000, window_seconds: 86400, source: "owner_stated" }, usage: { queries_used: 0, queries_remaining: 20000, background_queries_remaining: 12000, grabs_used: 0, grabs_remaining: 400 }, pacing: { consecutive_failures: 528, last_outcome: "rate_limited", last_outcome_at: now } },
  ] } }))
  await page.route(/\/api\/v1\/system\/stale-outbox$/, (route) => route.fulfill({ json: { data: { older_than_days: 30, cutoff: now, total: staleTotal, oldest_at: "2026-11-17T16:26:00Z", by_type: [{ event_type: "workflow.search_requested", count: 8804 }, { event_type: "workflow.discovery_rescan_requested", count: 2746 }] } } }))
  let retiredBody: unknown
  await page.route("**/api/v1/system/stale-outbox/retire", (route) => {
    retiredBody = route.request().postDataJSON()
    staleTotal = 0
    return route.fulfill({ json: { data: { retired: 12074, older_than_days: 30, cutoff: now } } })
  })
  await page.goto("/status")
  await expect(page.getByRole("heading", { level: 1, name: "Status" })).toBeVisible()
  await expect(page.getByText("Der er noget, du skal se på")).toBeVisible()
  await expect(page.getByText("treasure-maps", { exact: true })).toBeVisible()
  await expect(page.getByText(/ny nøgle eller ny kvote/).first()).toBeVisible()
  await expect(page.getByRole("button", { name: "Ryd gamle hændelser op" })).toBeVisible()
  expect(writes).toEqual([])
  await page.getByRole("button", { name: "Ryd gamle hændelser op" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("aktive opgaver bliver ikke rørt")
  expect(writes).toEqual([])
  await dialog.getByRole("button", { name: "Ryd op" }).click()
  await expect.poll(() => retiredBody).toMatchObject({ confirm: true, older_than_days: 30 })
  await expect(page.getByRole("status").filter({ hasText: /12\.074 gamle hændelser er ryddet op/ })).toBeVisible()
})

test("Status never claims everything is fine when a read fails", async ({ page }) => {
  await mockApi(page)
  const failed = (route: Route) => route.fulfill({ status: 500, json: { error: { code: "internal_error", message: "Failed" } } })
  await page.route("**/api/v1/system/health", failed)
  await page.route("**/api/v1/system/catalogs?*", failed)
  await page.goto("/status")
  await expect(page.getByRole("heading", { level: 1, name: "Status" })).toBeVisible()
  await expect(page.getByText("Kan ikke vurdere alt lige nu")).toBeVisible()
  await expect(page.getByText("Alt kører")).toHaveCount(0)
  // What could not be read, what else is known, and a way to try again.
  await expect(page.getByText("Kunne ikke læse databasen og katalogerne · Opsætningen mangler: Forbind AltMount, Biblioteker og kvalitet")).toBeVisible()
  await page.unroute("**/api/v1/system/health", failed)
  await page.unroute("**/api/v1/system/catalogs?*", failed)
  await page.getByRole("button", { name: "Prøv igen" }).click()
  await expect(page.getByText("Der er noget, du skal se på")).toBeVisible()
  await expect(page.getByRole("button", { name: "Prøv igen" })).toHaveCount(0)
})

test("Status names what the set-up is missing and links to the guide", async ({ page }) => {
  await mockApi(page)
  await page.goto("/status")
  await expect(page.getByText("Opsætningen mangler: Forbind AltMount, Biblioteker og kvalitet")).toBeVisible()
  await page.getByRole("link", { name: "Åbn Kom i gang" }).click()
  await expect(page).toHaveURL(/\/kom-i-gang$/)
})
