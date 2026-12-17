import { expect, test } from "@playwright/test"

import { mockApi, mockPlayback } from "./mock-api"

function localNoon(offset: number): string {
  const parts = new Intl.DateTimeFormat("en-CA", { timeZone: "Europe/Copenhagen", year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(new Date())
  const value = Object.fromEntries(parts.map((part) => [part.type, part.value]))
  const day = new Date(Date.UTC(Number(value.year), Number(value.month) - 1, Number(value.day) + offset))
  return `${day.getUTCFullYear()}-${String(day.getUTCMonth() + 1).padStart(2, "0")}-${String(day.getUTCDate()).padStart(2, "0")}T12:00:00Z`
}

function playbackSession(id: string, viewer: string, title: string, dayOffset = 0, extra = {}) {
  const startedAt = localNoon(dayOffset)
  const endedAt = new Date(Date.parse(startedAt) + 1_800_000).toISOString()
  return {
    id, viewer, profile: "main", kind: "movie", title, source: "Usenet", position_bytes: 10, size_bytes: 100, bytes_sent: 10,
    bits_per_second: 0, state: "stopped", started_at: startedAt, last_activity: endedAt, ended_at: endedAt, ...extra,
  }
}

test("the streaming summary metrics fit their cards on a 390px phone", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "explicit 390px viewport check")
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  const history = [
    ...Array.from({ length: 9 }, (_, index) => playbackSession(`today-${index}`, "Mikkel", "Avengers: Doomsday", 0)),
    ...[-1, -2, -3, -4, -5].flatMap((offset) => Array.from({ length: 27 }, (_, index) => playbackSession(`day${offset}-${index}`, "Liv", "Frost", offset))),
    ...Array.from({ length: 22 }, (_, index) => playbackSession(`day-6-${index}`, "Liv", "Frost", -6)),
  ]
  await mockPlayback(page, { live: [], history, shield: { enabled: true, active: false, live_streams: 0 } })
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [
    { profile: "main", premeasure: { started: localNoon(-1), running: false, total: 20, covered: 19, from_library: 2, missing: 1, covered_tonight: 1, first_screen: { films: 20, covered: 19 }, missing_reasons: [], missing_titles: [] }, searches: [] },
    { profile: "kids", premeasure: { started: localNoon(-1), running: false, total: 24, covered: 20, from_library: 2, missing: 4, covered_tonight: 1, first_screen: { films: 24, covered: 20 }, missing_reasons: [], missing_titles: [] }, searches: [] },
  ] } }))
  await page.goto("/")
  const summary = page.locator("section").filter({ has: page.getByRole("heading", { name: "Nuvio og Stremio" }) })
  await expect(summary.getByTestId("streaming-metric")).toHaveCount(2)
  const today = summary.getByTestId("streaming-metric").filter({ hasText: "I dag" })
  const week = summary.getByTestId("streaming-metric").filter({ hasText: "Sidste 7 dage" })
  await expect(today).toContainText("9")
  await expect(week).toContainText("166")
  await expect(summary.getByRole("link", { name: /Klargøring.*Voksen 95 %.*Børn og Unge 83 %/ })).toBeVisible()

  const cards = await summary.getByTestId("streaming-metric").evaluateAll((nodes) => nodes.map((node) => {
    const card = node.getBoundingClientRect()
    const overflowing = [...node.querySelectorAll("span")].filter((span) => {
      const rect = span.getBoundingClientRect()
      return rect.left < card.left - 1 || rect.right > card.right + 1 || rect.top < card.top - 1 || rect.bottom > card.bottom + 1 || span.scrollWidth > span.clientWidth + 1
    }).map((span) => span.textContent)
    return { left: card.left, right: card.right, top: card.top, bottom: card.bottom, overflowing }
  }))
  for (const card of cards) expect(card.overflowing, "metric content stays inside its card").toEqual([])
  const [first, second] = cards
  const intersects = !(first.right <= second.left + 1 || second.right <= first.left + 1 || first.bottom <= second.top + 1 || second.bottom <= first.top + 1)
  expect(intersects, "the two metric cards do not overlap").toBe(false)
  const pageOverflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(pageOverflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
})

test("streaming overview does not show empty successes when playback fails", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  await mockPlayback(page, { status: 500 })
  await page.goto("/")
  await expect(page.getByRole("heading", { name: "Oversigt" })).toBeVisible()
  await expect(page.getByRole("heading", { name: "Live afspilning" })).toBeVisible()
  await expect(page.getByRole("alert").first()).toContainText("Kunne ikke hente data")
  await expect(page.getByText("Kan ikke vises lige nu.").first()).toBeVisible()
  await expect(page.getByText("Ingen har set noget de sidste 7 dage.")).toHaveCount(0)
  await expect(page.getByText("Ingen problemer fundet i de gennemgåede afspilninger.")).toHaveCount(0)
})

test("a failed readiness read keeps streaming metrics and reports visible", async ({ page }) => {
  await mockApi(page, { supportTickets: [{ id: "t", viewer: "Liv", profile: "kids", title: "Frost", category: "other", message: "", telemetry: {}, status: "open", reply: "", created_at: new Date().toISOString() }] })
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  await mockPlayback(page, { live: [], history: [playbackSession("a", "Liv", "Frost")], shield: { enabled: true, active: false, live_streams: 0 } })
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ status: 500, json: { error: { code: "internal_error", message: "Readiness read failed" } } }))
  await page.goto("/")
  const summary = page.locator("section").filter({ has: page.getByRole("heading", { name: "Nuvio og Stremio" }) })
  await expect(summary.getByTestId("streaming-metric").filter({ hasText: "I dag" })).toContainText("1")
  await expect(summary.getByRole("link", { name: /Fejlrapporter.*1 åben/ })).toBeVisible()
  await expect(summary.getByRole("link", { name: /Klargøring.*Kan ikke vises/ })).toBeVisible()
  await expect(summary.getByRole("link", { name: /Ingen profiler/ })).toHaveCount(0)
})

test("segmented filters support arrow, Home and End keyboard navigation", async ({ page }) => {
  await mockApi(page)
  await page.goto("/fejlrapporter")
  const group = page.getByRole("radiogroup", { name: "Vis" })
  const open = group.getByRole("radio", { name: /^Åbne/ })
  const resolved = group.getByRole("radio", { name: /^Løste/ })
  const all = group.getByRole("radio", { name: /^Alle/ })
  await expect(open).toHaveAttribute("aria-checked", "true")
  await open.focus()
  await page.keyboard.press("ArrowRight")
  await expect(resolved).toBeFocused()
  await expect(resolved).toHaveAttribute("aria-checked", "true")
  await page.keyboard.press("End")
  await expect(all).toBeFocused()
  await expect(all).toHaveAttribute("aria-checked", "true")
  await page.keyboard.press("Home")
  await expect(open).toBeFocused()
  await expect(open).toHaveAttribute("aria-checked", "true")
})
