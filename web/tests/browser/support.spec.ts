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

test("the menu shows how many problem reports are open", async ({ page }) => {
  await mockApi(page)
  const open = (id: string) => ({ id, viewer: "Liv", profile: "kids", title: "Frost", category: "other", message: "", telemetry: {}, status: "open", reply: "", created_at: new Date().toISOString() })
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [open("a"), open("b")] } }))
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto("/")
  await expect(page.getByRole("navigation", { name: "Hovedmenu" }).getByRole("link", { name: /Fejlrapporter/ })).toContainText("2")
})

test("a reported release can be banned from Nuvio and the ban lifted again", async ({ page }) => {
  const writes = await mockApi(page)
  const ticket = { id: "t1", viewer: "Liv", profile: "kids", title: "Frost", category: "danish_audio", message: "", telemetry: { release: "Frost.2013.ENGLISH.1080p" }, status: "open", reply: "", created_at: new Date().toISOString() }
  let bans: Array<Record<string, unknown>> = []
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [ticket] } }))
  await page.route("**/api/v1/streaming/release-bans**", async (route) => {
    const method = route.request().method()
    if (method === "POST") {
      const body = route.request().postDataJSON()
      writes.push({ method, path: "/api/v1/streaming/release-bans", body })
      bans = [{ key: "frost2013english1080p", release: body.release, reason: body.reason, created_at: new Date().toISOString() }]
      return route.fulfill({ status: 201, json: { data: bans[0] } })
    }
    if (method === "DELETE") {
      writes.push({ method, path: new URL(route.request().url()).pathname, body: null })
      bans = []
      return route.fulfill({ status: 204 })
    }
    return route.fulfill({ json: { data: bans } })
  })
  await page.goto("/fejlrapporter")
  await page.getByRole("button", { name: "Spær udgivelsen i Nuvio" }).click()
  await expect.poll(() => writes.at(-1)?.body).toEqual({ release: "Frost.2013.ENGLISH.1080p", reason: "Fejlrapport: Mangler dansk tale" })
  const list = page.getByRole("list", { name: "Spærrede udgivelser" })
  await expect(list).toContainText("Frost.2013.ENGLISH.1080p")
  await list.getByRole("button", { name: /Fjern spærring/ }).click()
  await expect.poll(() => writes.at(-1)?.method).toBe("DELETE")
  await expect(list).toHaveCount(0)
})
