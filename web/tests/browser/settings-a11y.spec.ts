import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

const now = new Date().toISOString()

const destinations = [
  { id: "dest-1", name: "Telegram til familien", endpoint: "https://hooks.example.test/telegram/very-long-path-that-keeps-going", allow_http: false, enabled: true, events: ["workflow.completed", "workflow.failed"], created_at: now, updated_at: now },
  { id: "dest-2", name: "Discord om fejl", endpoint: "https://hooks.example.test/discord", allow_http: false, enabled: false, events: [], created_at: now, updated_at: now },
]

const deliveries = [
  { id: "del-1", destination_id: "dest-1", destination: "Telegram til familien", audit_event_id: "evt-1", payload: { event_id: "evt-1", action: "workflow.completed", aggregate_type: "workflow", aggregate_id: ids.attention, occurred_at: now }, state: "delivered", attempts: 1, response_status: 204, created_at: now, delivered_at: now },
  { id: "del-2", destination_id: "dest-2", destination: "Discord om fejl", audit_event_id: "evt-2", payload: { event_id: "evt-2", action: "workflow.failed", aggregate_type: "workflow", aggregate_id: ids.attention, occurred_at: now }, state: "failed", attempts: 3, response_status: 500, last_error: "Modtageren svarede med en fejl: https://hooks.example.test/discord returnerede 500 Internal Server Error efter tre forsøg.", created_at: now },
]

const backupOverview = {
  configured: true, format: "mmbackup", restore_verification: "isolated", automatic_deletion: false, production_restore: false,
  key_file: "/var/lib/media-manager/backup.key",
  schedule: { enabled: true, hour_utc: 2, keep_daily: 14, keep_weekly: 8 },
  offsite: { configured: true, kind: "s3", prefix: "media-manager/backup/" },
  records: [
    { id: "b1", state: "verified", format: "mmbackup", filename: "media-manager-2026-12-15.mmbackup", size_bytes: 12_345_678, attempts: 1, created_at: now, completed_at: now, offsite_state: "uploaded", offsite_key: "media-manager/backup/media-manager-2026-12-15.mmbackup", offsite_uploaded_at: now },
    { id: "b2", state: "failed", format: "mmbackup", attempts: 2, created_at: now, last_error: "Backup-nøglen mangler, så filen kunne ikke krypteres.", offsite_state: "failed", offsite_error: "Den eksterne kopi kunne ikke uploades." },
    { id: "b3", state: "verified", format: "mmbackup", filename: "media-manager-2026-12-14.mmbackup", size_bytes: 11_000_000, attempts: 1, created_at: now, completed_at: now, automatic: true, local_file_deleted: true, offsite_state: "uploaded", offsite_uploaded_at: now },
  ],
}

const viewers = [
  { name: "Mor", profile: "main", device: "hd", dolby_vision: "no", max_concurrent_streams: 2, manifest_url: "https://stremio.example.test/v/mor/manifest.json", portal_url: "https://stremio.example.test/min-side/mor", created_at: now },
  { name: "Liv", profile: "kids", device: "mobile", dolby_vision: "", manifest_url: "https://stremio.example.test/v/liv/manifest.json", created_at: now, expires_at: "2027-01-01T00:00:00Z" },
]

const pages: Array<[string, string, string]> = [
  ["/indstillinger/stremio", "Indstillinger", "Personer"],
  ["/indstillinger/moduler", "Indstillinger", "Moduler"],
  ["/indstillinger/notifikationer", "Indstillinger", "Notifikationer"],
  ["/system/backup", "System", "Backup"],
]

const viewports: Array<[string, { width: number; height: number }]> = [
  ["desktop", { width: 1280, height: 800 }],
  ["390x844", { width: 390, height: 844 }],
]

for (const [viewportName, viewport] of viewports) {
  test.describe(viewportName, () => {
    test.use({ viewport })
    for (const [path, heading, section] of pages) {
      test(`${path} passes the axe check at ${viewportName}`, async ({ page }) => {
        test.skip(test.info().project.name !== "desktop", "the spec sets its own desktop and phone viewports")
        await mockApi(page)
        await page.route("**/api/v1/settings/stremio/viewers", (route) => route.fulfill({ json: { data: viewers } }))
        await page.route("**/api/v1/settings/notifications", (route) => route.fulfill({ json: { data: destinations } }))
        await page.route("**/api/v1/notifications/deliveries**", (route) => route.fulfill({ json: { data: deliveries } }))
        await page.route(/\/api\/v1\/backups$/, (route) => route.fulfill({ json: { data: backupOverview } }))
        await page.goto(path)
        await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible()
        await expect(page.getByRole("heading", { name: section })).toBeVisible()
        if (path === "/indstillinger/stremio") {
          await page.getByRole("button", { name: "Indstillinger for Liv" }).click()
          await expect(page.getByLabel("Samtidige streams for Liv")).toBeVisible()
        }
        if (path === "/indstillinger/notifikationer") {
          await expect(page.getByText("Telegram til familien").first()).toBeVisible()
          await expect(page.getByText("Modtageren svarede med en fejl").first()).toBeVisible()
        }
        if (path === "/system/backup") {
          await expect(page.getByText("Backup-nøglen mangler").first()).toBeVisible()
          await expect(page.getByRole("link", { name: /Hent fil: backup fra/ }).first()).toBeVisible()
        }
        await page.waitForLoadState("networkidle")
        const results = await new AxeBuilder({ page }).analyze()
        expect(results.violations.map((violation) => ({
          id: violation.id,
          nodes: violation.nodes.map((node) => `${node.target.join(" ")}: ${node.failureSummary ?? violation.help}`),
        }))).toEqual([])
      })
    }
  })
}
