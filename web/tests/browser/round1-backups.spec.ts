import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test.beforeEach(async ({ page }) => {
  await page.route("**/*", (route) => new URL(route.request().url()).hostname === "127.0.0.1" ? route.fallback() : route.abort())
})

for (const state of ["unconfigured", "pending", "failed", "uploaded", "missing-date", "disabled-after-upload"] as const) {
  test(`backup evidence stays truthful for ${state}`, async ({ page }) => {
    const writes = await mockApi(page)
    const uploaded = state === "uploaded" || state === "disabled-after-upload"
    const configured = state !== "unconfigured" && state !== "disabled-after-upload"
    await page.route("**/api/v1/backups", (route) => route.fulfill({ json: { data: {
      configured: true, format: "mmbackup", restore_verification: "isolated temporary database and exact schema version", automatic_deletion: false, production_restore: false,
      offsite: { configured, kind: configured ? "s3" : "", prefix: "" },
      records: [{ id: "backup1", state: "verified", format: "mmbackup", attempts: 1, created_at: "2026-01-01T00:00:00Z", completed_at: "2026-01-01T01:00:00Z", ...(uploaded ? { offsite_state: "uploaded", offsite_uploaded_at: "2026-01-01T02:00:00Z" } : state === "failed" ? { offsite_state: "failed" } : state === "missing-date" ? { offsite_state: "uploaded" } : {}) }],
    } } }))
    await page.goto("/system/backup")
    await expect(page.getByText("Database kontrolleret", { exact: true })).toBeVisible()
    await expect(page.getByText("Ekstern kopiering er sat op.", { exact: true })).toHaveCount(configured ? 1 : 0)
    await expect(page.getByText("Backup indeholder kun databasen. Medier, filer", { exact: false })).toBeVisible()
    const databaseOnly = page.locator("p").filter({ hasText: "Backup indeholder kun databasen." })
    await expect(databaseOnly).toContainText(".env.stremio")
    await expect(databaseOnly).toContainText("addon-token")
    await expect(databaseOnly).toContainText("kids-addon-token")
    await expect(databaseOnly).toContainText("STREMIO_ADDON_TOKEN")
    await expect(databaseOnly).toContainText("STREMIO_KIDS_ADDON_TOKEN")
    await expect(page.getByText("Den aktive katalogopsætning", { exact: false })).toBeVisible()
    await expect(page.getByText("egne billeder til samlinger", { exact: false })).toBeVisible()
    await expect(page.getByText("Gem backup-nøglen og nøglen til gemte forbindelser", { exact: false })).toBeVisible()
    await expect(page.getByText("Ekstern kopi bekræftet", { exact: true })).toHaveCount(uploaded ? 1 : 0)
    await expect(page.getByText("Senest bekræftede eksterne kopi:", { exact: false })).toHaveCount(uploaded ? 1 : 0)
    if (!uploaded) await expect(page.getByText("Ingen gennemført ekstern kopi er dokumenteret", { exact: false })).toBeVisible()
    if (state === "failed") await expect(page.getByText("Ekstern kopiering fejlede", { exact: true })).toBeVisible()
    if (state === "pending") await expect(page.getByText("Afventer ekstern kopi", { exact: true })).toBeVisible()
    if (state === "missing-date") await expect(page.getByText("Ekstern kopi mangler fuld bekræftelse", { exact: true })).toBeVisible()
    await expect(page.getByText(/Sidste fulde gendannelse/)).toHaveCount(0)
    expect(writes).toEqual([])
  })
}

test("a deleted backup file is not shown as a checked backup", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/backups", (route) => route.fulfill({ json: { data: {
    configured: true, format: "mmbackup", restore_verification: "isolated temporary database and exact schema version", automatic_deletion: false, production_restore: false,
    offsite: { configured: false, kind: "", prefix: "" },
    records: [{ id: "deleted1", state: "verified", format: "mmbackup", attempts: 1, created_at: "2026-01-01T00:00:00Z", completed_at: "2026-01-01T01:00:00Z", local_file_deleted: true }],
  } } }))
  await page.goto("/system/backup")
  await expect(page.getByText("Filen er slettet", { exact: true })).toBeVisible()
  await expect(page.getByText("Database kontrolleret", { exact: true })).toHaveCount(0)
  await expect(page.getByText("Ingen prøvegendannelse af databasen er gennemført endnu.", { exact: true })).toBeVisible()
})

test("Status says when the newest backup is late and when backups are off", async ({ page }) => {
  await mockApi(page)
  let configured = true
  const hoursAgo = (hours: number) => new Date(Date.now() - hours * 3_600_000).toISOString()
  let age = 30
  await page.route("**/api/v1/backups", (route) => route.fulfill({ json: { data: {
    configured, format: "mmbackup", restore_verification: "isolated", automatic_deletion: false, production_restore: false,
    offsite: { configured: false, kind: "", prefix: "" },
    records: [{ id: "b1", state: "verified", format: "mmbackup", filename: "b1.mmbackup", attempts: 1, created_at: hoursAgo(age), completed_at: hoursAgo(age) }],
  } } }))
  await page.goto("/status")
  await expect(page.getByText("Den nyeste backup er mere end 26 timer gammel", { exact: false })).toBeVisible()
  age = 3
  await page.reload()
  await expect(page.getByText("Seneste verificerede backup", { exact: false })).toBeVisible()
  await expect(page.getByText("mere end 26 timer gammel", { exact: false })).toHaveCount(0)
  configured = false
  await page.reload()
  await expect(page.getByText("Der bliver ikke taget backup, fordi serveren mangler en backup-nøgle", { exact: false })).toBeVisible()
})
