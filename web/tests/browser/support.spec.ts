import { expect, test } from "@playwright/test"

import { mockApi, type MockSupportTicket } from "./mock-api"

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

test("a failed count read does not present zero reports or hide the open list", async ({ page }) => {
  await mockApi(page, { supportTickets: [openReport] })
  await page.route("**/api/v1/support/tickets**", (route) => {
    const url = new URL(route.request().url())
    if (url.pathname === "/api/v1/support/tickets" && !url.search) {
      return route.fulfill({ status: 500, json: { error: { code: "internal_error", message: "Counts failed" } } })
    }
    return route.fallback()
  })
  await page.goto("/fejlrapporter")
  await expect(page.getByRole("article").filter({ hasText: "Frost" })).toBeVisible()
  await expect(page.getByRole("radio", { name: /^Åbne/ })).not.toContainText("0")
  await expect(page.getByRole("alert")).toContainText("Kunne ikke hente data")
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
  const dialog = page.getByRole("dialog", { name: "Spær udgivelsen i Nuvio for alle?" })
  await expect(dialog).toContainText("Frost.2013.ENGLISH.1080p")
  await dialog.getByRole("button", { name: "Spær udgivelsen", exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect.poll(() => writes.at(-1)?.body).toEqual({ release: "Frost.2013.ENGLISH.1080p", reason: "Fejlrapport: Mangler dansk tale" })
  const list = page.getByRole("list", { name: "Spærrede udgivelser" })
  await expect(list).toContainText("Frost.2013.ENGLISH.1080p")
  await list.getByRole("button", { name: /Fjern spærring/ }).click()
  await expect.poll(() => writes.at(-1)?.method).toBe("DELETE")
  await expect(list).toHaveCount(0)
})

test("an automatic release ban on a report can be undone with one click", async ({ page }) => {
  const writes = await mockApi(page)
  const ticket = {
    id: "t1", viewer: "Liv", profile: "kids", title: "Frost", category: "danish_audio", message: "",
    telemetry: { release: "Frost.2013.ENGLISH.1080p" }, status: "open", reply: "Den udgave, du så, har ikke dansk tale. Næste gang du åbner titlen, viser vi en anden udgave.",
    created_at: new Date().toISOString(),
    actions: [{
      id: "a1", kind: "ban_release", status: "applied", release: "Frost.2013.ENGLISH.1080p",
      detail: "Udgaven har ingen dansk tale og er skjult for denne titel, indtil du fortryder.",
      undo_key: "frost2013english1080p|movie:tt2294629", created_at: new Date().toISOString(),
    }],
  }
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [ticket] } }))
  await page.route("**/api/v1/support/tickets/*/actions/*/undo", (route) => {
    writes.push({ method: "POST", path: new URL(route.request().url()).pathname, body: null })
    ticket.actions[0].status = "undone"
    return route.fulfill({ json: { data: ticket } })
  })
  await page.goto("/fejlrapporter")
  const card = page.getByRole("article").filter({ hasText: "Frost" })
  const actions = card.getByLabel("Automatiske handlinger for Frost")
  await expect(actions).toContainText("Udgaven har ingen dansk tale og er skjult for denne titel")
  await expect(actions).toContainText("Udført")
  await actions.getByRole("button", { name: /Fortryd automatisk handling/ }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/support/tickets/t1/actions/a1/undo", body: null })
  await expect(card).toContainText("Fortrudt")
  await expect(actions.getByRole("button", { name: /Fortryd automatisk handling/ })).toHaveCount(0)
})

test("Starter ikke reports show the title-scoped failed-release action", async ({ page }) => {
  await mockApi(page)
  const ticket = {
    id: "t2", viewer: "Liv", profile: "kids", title: "Frost", category: "wont_start", message: "", telemetry: { release: "Frost.2013.ENGLISH.1080p" },
    status: "open", reply: "Udgaven kunne ikke starte. Næste gang du åbner titlen, viser vi en anden udgave.", created_at: new Date().toISOString(),
    actions: [{ id: "a2", kind: "fail_release", status: "applied", release: "Frost.2013.ENGLISH.1080p", detail: "Udgaven er markeret som defekt for denne titel i 7 dage.", created_at: new Date().toISOString() }],
  }
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [ticket] } }))
  await page.goto("/fejlrapporter")
  const card = page.getByRole("article").filter({ hasText: "Frost" })
  await expect(card).toContainText("Starter ikke")
  await expect(card).toContainText("Udgaven er markeret som defekt for denne titel i 7 dage")
  await expect(card.getByRole("button", { name: /Fortryd automatisk handling/ })).toBeVisible()
})

const openReport: MockSupportTicket = {
  id: "0190a1b2-0000-7000-8000-000000000001", viewer: "Liv", profile: "kids", title: "Frost", kind: "movie", category: "danish_audio",
  message: "Kun engelsk", status: "open", reply: "", created_at: new Date().toISOString(),
  telemetry: { release: "Frost.2013.1080p.WEB", source: "Usenet", indexer: "NZBgeek", quality: "1080p", size_bytes: 6_000_000_000, duration_seconds: 6000, peak_bits_per_second: 20_000_000, position_bytes: 300_000_000 },
}

test("Fejlrapporter shows an open report from the shared mock and saves the answer", async ({ page }) => {
  const writes = await mockApi(page, { supportTickets: [openReport] })
  await page.goto("/fejlrapporter")
  const card = page.getByRole("article").filter({ hasText: "Frost" })
  await expect(card).toContainText("Mangler dansk tale")
  await expect(card).toContainText("Kun engelsk")
  await expect(card).toContainText("Frost.2013.1080p.WEB")
  await expect(card).toContainText("8 Mbit/s")
  await expect(card).toContainText("5 %")
  await card.getByLabel(/Svar til Liv/).fill("Nu er der en dansk udgave")
  await card.getByRole("button", { name: "Marker som løst" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({
    method: "POST",
    path: `/api/v1/support/tickets/${openReport.id}/resolve`,
    body: { reply: "Nu er der en dansk udgave" },
  })
  await expect(page.getByText("Ingen åbne rapporter")).toBeVisible()
})

test("a report's release is only banned in Nuvio after confirmation", async ({ page }) => {
  const writes = await mockApi(page, { supportTickets: [openReport] })
  await page.goto("/fejlrapporter")
  const card = page.getByRole("article").filter({ hasText: "Frost" })
  const banButton = card.getByRole("button", { name: "Spær udgivelsen i Nuvio" })
  await expect(banButton).toHaveClass(/text-bad/)
  const dialog = page.getByRole("dialog", { name: "Spær udgivelsen i Nuvio for alle?" })

  await banButton.click()
  await expect(dialog).toBeVisible()
  await expect(dialog).toContainText("Frost.2013.1080p.WEB")
  await expect(dialog).toContainText("Den vises ikke mere for nogen, heller ikke fra andre indexere.")
  await dialog.getByRole("button", { name: "Fortryd" }).click()
  await expect(dialog).toHaveCount(0)
  await expect.poll(() => writes.filter((write) => write.path === "/api/v1/streaming/release-bans")).toEqual([])

  await banButton.click()
  await dialog.getByRole("button", { name: "Spær udgivelsen", exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect.poll(() => writes.find((write) => write.path === "/api/v1/streaming/release-bans")).toEqual({
    method: "POST",
    path: "/api/v1/streaming/release-bans",
    body: { release: "Frost.2013.1080p.WEB", reason: "Fejlrapport: Mangler dansk tale" },
  })
  await expect(page.getByRole("list", { name: "Spærrede udgivelser" })).toContainText("Frost.2013.1080p.WEB")
})

test("an automatic self-healing action on a report can be undone through the shared mock", async ({ page }) => {
  const writes = await mockApi(page, {
    supportTickets: [{
      ...openReport,
      actions: [{
        id: "a1", kind: "ban_release", status: "applied", release: "Frost.2013.ENGLISH.1080p",
        detail: "Udgaven har ingen dansk tale og er skjult for denne titel, indtil du fortryder.",
        undo_key: "frost2013english1080p|movie:tt2294629", created_at: new Date().toISOString(),
      }],
    }],
  })
  await page.goto("/fejlrapporter")
  const card = page.getByRole("article").filter({ hasText: "Frost" })
  const actions = card.getByLabel("Automatiske handlinger for Frost")
  await expect(actions).toContainText("Udført")
  await actions.getByRole("button", { name: /Fortryd automatisk handling/ }).click()
  await expect.poll(() => writes.at(-1)).toEqual({
    method: "POST",
    path: `/api/v1/support/tickets/${openReport.id}/actions/a1/undo`,
    body: null,
  })
  await expect(actions).toContainText("Fortrudt")
  await expect(actions.getByRole("button", { name: /Fortryd automatisk handling/ })).toHaveCount(0)
})

test("Fejlrapporter shows the empty state when no reports match", async ({ page }) => {
  await mockApi(page)
  await page.goto("/fejlrapporter")
  await expect(page.getByText("Ingen åbne rapporter")).toBeVisible()
  await expect(page.getByText(/kommer det her/)).toBeVisible()
})

test("Fejlrapporter counts each filter and shows the matching reports", async ({ page }) => {
  await mockApi(page, {
    supportTickets: [
      openReport,
      { ...openReport, id: "0190a1b2-0000-7000-8000-000000000002", title: "Testserien", status: "resolved", reply: "Rettet", resolved_at: new Date().toISOString(), telemetry: { release: "Testserien.S01E01.WEB" } },
    ],
  })
  await page.goto("/fejlrapporter")
  await expect(page.getByRole("radio", { name: /Åbne/ })).toContainText("1")
  await expect(page.getByRole("radio", { name: /Løste/ })).toContainText("1")
  await expect(page.getByRole("radio", { name: /Alle/ })).toContainText("2")
  await expect(page.getByRole("article").filter({ hasText: "Frost" })).toBeVisible()
  await page.getByRole("radio", { name: /Løste/ }).click()
  await expect(page.getByRole("article").filter({ hasText: "Testserien" })).toBeVisible()
  await expect(page.getByRole("article").filter({ hasText: "Frost" })).toHaveCount(0)
})

test("Fejlrapporter searches and filters by type, and keeps both across a reload", async ({ page }) => {
  await mockApi(page, {
    supportTickets: [
      { ...openReport, id: "s1", title: "Frost", viewer: "Søren", category: "danish_audio", message: "Året er galt" },
      { ...openReport, id: "s2", title: "Testserien", viewer: "Liv", category: "wrong_language", message: "Kun engelsk tale" },
      { ...openReport, id: "s3", title: "Testfilmen", viewer: "Mette", category: "danish_audio", message: "Ingen dansk tale" },
    ],
  })
  await page.goto("/fejlrapporter")
  await expect(page.getByText("3 af 3 rapporter")).toBeVisible()
  await expect(page.getByLabel("Type").locator("option")).toHaveText(["Alle", "Mangler dansk tale", "Forkert sprog"])

  await page.getByLabel("Søg i rapporter").fill("søren")
  await expect(page.getByText("1 af 3 rapporter")).toBeVisible()
  await page.getByLabel("Type").selectOption({ label: "Forkert sprog" })
  await expect(page.getByText("Ingen rapporter matcher")).toBeVisible()

  await page.getByLabel("Søg i rapporter").fill("ÅRET")
  await page.getByLabel("Type").selectOption({ label: "Mangler dansk tale" })
  await expect(page.getByText("1 af 3 rapporter")).toBeVisible()
  await expect(page.getByRole("article")).toHaveCount(1)
  await expect(page.getByRole("article")).toContainText("Frost")

  await page.reload()
  await expect(page.getByLabel("Søg i rapporter")).toHaveValue("ÅRET")
  await expect(page.getByLabel("Type")).toHaveValue("danish_audio")
  await expect(page.getByText("1 af 3 rapporter")).toBeVisible()
  await expect(page.getByRole("article")).toHaveCount(1)
  await expect(page.getByRole("article")).toContainText("Frost")

  await page.getByLabel("Søg i rapporter").fill("findes ikke")
  await expect(page.getByText("Ingen rapporter matcher")).toBeVisible()
  await page.getByRole("button", { name: "Nulstil" }).click()
  await expect(page.getByLabel("Søg i rapporter")).toHaveValue("")
  await expect(page.getByLabel("Type")).toHaveValue("")
  await expect(page.getByText("3 af 3 rapporter")).toBeVisible()
  await expect(page.getByRole("article")).toHaveCount(3)
})
