import { expect, test } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

test.beforeEach(async ({ page }) => {
  await page.route("**/*", (route) => new URL(route.request().url()).hostname === "127.0.0.1" ? route.fallback() : route.abort())
})

test("verified backups offer a download link while deleted local backups without offsite do not", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/backups", (route) => route.fulfill({ json: { data: {
    configured: true, format: "mmbackup", restore_verification: "isolated", automatic_deletion: false, production_restore: false,
    offsite: { configured: true, kind: "s3", prefix: "" },
    records: [
      { id: "bk-local", state: "verified", format: "mmbackup", filename: "mm-local.mmbackup", size_bytes: 2_000_000, attempts: 1, created_at: "2026-12-10T03:00:00Z", completed_at: "2026-12-10T03:01:00Z" },
      { id: "bk-offsite", state: "verified", format: "mmbackup", filename: "mm-offsite.mmbackup", size_bytes: 1_500_000, attempts: 1, local_file_deleted: true, offsite_state: "uploaded", offsite_uploaded_at: "2026-12-09T03:02:00Z", created_at: "2026-12-09T03:00:00Z", completed_at: "2026-12-09T03:01:00Z" },
      { id: "bk-gone", state: "verified", format: "mmbackup", filename: "mm-gone.mmbackup", size_bytes: 1_000_000, attempts: 1, local_file_deleted: true, created_at: "2026-12-08T03:00:00Z", completed_at: "2026-12-08T03:01:00Z" },
      { id: "bk-failed", state: "failed", format: "mmbackup", filename: "mm-failed.mmbackup", size_bytes: 0, attempts: 1, created_at: "2026-12-07T03:00:00Z", completed_at: "2026-12-07T03:01:00Z" },
      { id: "bk-noname", state: "verified", format: "mmbackup", size_bytes: 1_000_000, attempts: 1, created_at: "2026-12-06T03:00:00Z", completed_at: "2026-12-06T03:01:00Z" },
    ],
  } } }))
  await page.goto("/system/backup")
  const downloadLinks = page.getByRole("link", { name: /^Hent fil: backup fra/ })
  await expect(downloadLinks).toHaveCount(2)
  await expect(downloadLinks.nth(0)).toHaveAttribute("href", "/api/v1/backups/bk-local/download")
  await expect(downloadLinks.nth(1)).toHaveAttribute("href", "/api/v1/backups/bk-offsite/download")
  await page.getByRole("button", { name: /Vis 1 ældre backups/ }).click()
  await expect(downloadLinks).toHaveCount(2)
})

test("/system/afspilning redirects to /afspilning and System no longer duplicates the tab", async ({ page }) => {
  await mockApi(page)
  await page.goto("/system/afspilning")
  await expect(page).toHaveURL(/\/afspilning$/)
  await page.goto("/system")
  const nav = page.getByRole("navigation", { name: "System" })
  await expect(nav.getByRole("link", { name: "Afspilning" })).toHaveCount(0)
})

test("Afspilning supports selecting a 90-day history window", async ({ page }) => {
  await mockApi(page)
  const queries: string[] = []
  await page.route("**/api/v1/system/playback**", (route) => {
    queries.push(new URL(route.request().url()).search)
    return route.fulfill({ json: { data: { live: [], history: [] } } })
  })
  await page.goto("/afspilning")
  await page.getByRole("radio", { name: "90 dage" }).click()
  await expect.poll(() => queries.includes("?days=90")).toBe(true)
  await expect(page.getByText("Afspilninger (90 dage)")).toBeVisible()
})

test("Indstillinger -> Notifikationer displays the delivery log", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/notifications/deliveries**", (route) => route.fulfill({ json: { data: [
    { id: "d1", destination_id: "dest1", destination: "Discord", audit_event_id: "a1", payload: { event_id: "e1", action: "workflow.plex_confirmed", aggregate_type: "workflow", occurred_at: "2026-12-10T10:00:00Z" }, state: "delivered", attempts: 1, response_status: 204, created_at: "2026-12-10T10:00:00Z", delivered_at: "2026-12-10T10:00:01Z" },
    { id: "d2", destination_id: "dest1", destination: "Discord", audit_event_id: "a2", payload: { event_id: "e2", action: "backup.failed", aggregate_type: "backup", occurred_at: "2026-12-10T09:00:00Z" }, state: "failed", attempts: 3, response_status: 502, last_error: "upstream gateway timeout", created_at: "2026-12-10T09:00:00Z" },
  ] } }))
  await page.goto("/indstillinger/notifikationer")
  await expect(page.getByRole("heading", { name: "Seneste leveringer" })).toBeVisible()
  await expect(page.getByText("Leveret", { exact: true })).toBeVisible()
  await expect(page.getByText("Fejlede", { exact: true })).toBeVisible()
  await expect(page.getByText("HTTP 502", { exact: false })).toBeVisible()
  await expect(page.getByText("upstream gateway timeout")).toBeVisible()
  const failedRow = page.locator("li", { hasText: "upstream gateway timeout" })
  await expect(failedRow).toContainText("Backup fejlede")
  await expect(failedRow).toHaveClass(/border-l-bad/)
  await expect(page.locator("li", { hasText: "HTTP 204" })).not.toHaveClass(/border-l-bad/)
})

test("owner can block a candidate from a workflow and remove it under Kilder", async ({ page }) => {
  const writes = await mockApi(page)
  let blocks: Array<Record<string, unknown>> = []
  await page.route("**/api/v1/blocklist**", async (route) => {
    const method = route.request().method()
    const url = new URL(route.request().url())
    if (method === "POST") {
      const body = JSON.parse(route.request().postData() ?? "{}")
      writes.push({ method, path: url.pathname, body })
      const created = {
        id: "blk-1", scope: body.scope, indexer_name: "TestIndexer", media_id: ids.movie, media_title: "Testfilmen",
        release_title: "Testfilmen.2024.DANiSH.1080p.WEB-DL", reason: body.reason,
        expires_at: "2027-03-10T12:00:00Z", created_at: "2026-12-10T12:00:00Z", created_by: "owner",
      }
      blocks = [created]
      return route.fulfill({ status: 201, json: { data: created } })
    }
    if (method === "DELETE") {
      writes.push({ method, path: url.pathname, body: null })
      blocks = []
      return route.fulfill({ status: 204 })
    }
    return route.fulfill({ json: { data: blocks } })
  })

  await page.goto(`/arbejde/${ids.attention}`)
  await page.getByRole("button", { name: "Blokér", exact: true }).click()
  const dialog = page.getByRole("dialog", { name: "Blokér udgivelse" })
  await dialog.getByLabel("Begrundelse").fill("Forkerte danske undertekster")
  await dialog.getByRole("button", { name: "Blokér", exact: true }).click()
  await expect.poll(() => writes.at(-1)).toEqual({
    method: "POST",
    path: "/api/v1/blocklist",
    body: { candidate_id: "cand-1", scope: "native_release", reason: "Forkerte danske undertekster", retention_days: 90 },
  })

  await page.goto("/kilder")
  await expect(page.getByRole("heading", { name: "Blokerede udgivelser" })).toBeVisible()
  await expect(page.getByText("Testfilmen.2024.DANiSH.1080p.WEB-DL")).toBeVisible()
  await expect(page.getByText("Forkerte danske undertekster")).toBeVisible()
  await page.getByRole("button", { name: "Fjern", exact: true }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "DELETE", path: "/api/v1/blocklist/blk-1", body: null })
  await expect(page.getByText("Ingen blokerede udgivelser")).toBeVisible()

  await page.getByRole("button", { name: "Tilføj blokering" }).click()
  const picker = page.getByRole("dialog", { name: "Blokér udgivelse" })
  await picker.getByRole("button", { name: "Vælg Testfilmen.2024.DANiSH.1080p.WEB-DL" }).click()
  await picker.getByLabel("Begrundelse").fill("Dårlig lyd")
  await picker.getByRole("button", { name: "Blokér", exact: true }).click()
  await expect.poll(() => writes.at(-1)).toEqual({
    method: "POST",
    path: "/api/v1/blocklist",
    body: { candidate_id: "cand-observed", scope: "native_release", reason: "Dårlig lyd", retention_days: 90 },
  })
  await expect(page.getByText("Dårlig lyd")).toBeVisible()
})

test("/tilfoej avoids full catalog paging and checks existing titles by TMDB IDs", async ({ page }) => {
  await mockApi(page)
  const mediaReads: string[] = []
  page.on("request", (req) => {
    const url = new URL(req.url())
    if (url.pathname === "/api/v1/media") mediaReads.push(url.search)
  })
  await page.route("**/api/v1/discovery/search**", (route) => route.fulfill({ json: { data: {
    page: 1, totalPages: 1, totalResults: 2,
    results: [
      { id: 1, mediaType: "movie", title: "Testfilmen", releaseDate: "2024-01-01" },
      { id: 99, mediaType: "movie", title: "Nyfilmen", releaseDate: "2025-05-01" },
    ],
  } } }))
  await page.goto("/tilfoej")
  await page.waitForLoadState("networkidle")
  expect(mediaReads).toEqual([])
  await page.getByLabel("Titel").fill("Testfilmen")
  await page.getByRole("button", { name: "Søg", exact: true }).click()
  await expect(page.getByText("I biblioteket")).toBeVisible()
  expect(mediaReads).toEqual(["?tmdb_ids=1,99"])
})
