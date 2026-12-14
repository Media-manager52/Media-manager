import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Fejlrapporter shows a report with its playback details and resolves it with a reply", async ({ page }) => {
  const writes = await mockApi(page)
  const ticket = {
    id: "0190a1b2-0000-7000-8000-000000000001", viewer: "Liv", profile: "kids", title: "Frost", kind: "movie", category: "danish_audio",
    message: "Kun engelsk", status: "open", reply: "", created_at: new Date().toISOString(),
    telemetry: { release: "Frost.2013.1080p.WEB", source: "Usenet", indexer: "NZBgeek", quality: "1080p", size_bytes: 6_000_000_000, duration_seconds: 6000, peak_bits_per_second: 20_000_000, position_bytes: 300_000_000 },
  }
  await page.route("**/api/v1/support/tickets**", async (route) => {
    if (route.request().method() === "POST") {
      const body = route.request().postDataJSON()
      writes.push({ method: "POST", path: new URL(route.request().url()).pathname, body })
      Object.assign(ticket, { status: "resolved", reply: body.reply })
      return route.fulfill({ json: { data: ticket } })
    }
    return route.fulfill({ json: { data: [ticket] } })
  })
  await page.goto("/fejlrapporter")
  const card = page.getByRole("article").filter({ hasText: "Frost" })
  await expect(card).toContainText("Mangler dansk tale")
  await expect(card).toContainText("Kun engelsk")
  await expect(card).toContainText("Frost.2013.1080p.WEB")
  await expect(card).toContainText("8 Mbit/s")
  await expect(card).toContainText("5 %")
  await card.getByLabel(/Svar til Liv/).fill("Nu er der en dansk udgave")
  await card.getByRole("button", { name: "Marker som løst" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: `/api/v1/support/tickets/${ticket.id}/resolve`, body: { reply: "Nu er der en dansk udgave" } })
})
