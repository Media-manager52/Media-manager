import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

/** Noon in Copenhagen on a day relative to today, so daily buckets are unambiguous. */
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

test("with the Plex module off the overview is about streaming", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [], history: [
    playbackSession("a", "Liv", "Frost"), playbackSession("b", "Far", "Frost", -1, { failure_code: "dead_release" }),
  ], shield: { enabled: true, active: false, live_streams: 0 } } } }))
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [{ profile: "main", premeasure: { started: new Date().toISOString(), running: false, total: 10, covered: 8, from_library: 1, missing: 2, covered_tonight: 0, first_screen: { films: 20, covered: 15 }, missing_reasons: [], missing_titles: [] }, searches: [] }] } }))
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [{ id: "t", viewer: "Liv", profile: "kids", title: "Frost", category: "other", message: "", telemetry: {}, status: "open", reply: "", created_at: new Date().toISOString() }] } }))
  await page.goto("/")
  await expect(page.getByRole("heading", { name: "Oversigt" })).toBeVisible()
  const summary = page.locator("section").filter({ has: page.getByRole("heading", { name: "Nuvio og Stremio" }) })
  await expect(summary).toBeVisible()
  await expect(summary.getByRole("link", { name: /Voksen 75 %/ })).toBeVisible()
  await expect(summary.getByRole("link", { name: /Fejlrapporter.*1 åben/ })).toBeVisible()
  await expect(summary.getByRole("link", { name: /Afspilningsskjold.*Slået til/ })).toBeVisible()
  await expect(summary.getByRole("img", { name: /Afspilninger de sidste 7 dage/ })).toBeVisible()
  await expect(page.getByText("Problem: Afspilningen fejlede")).toBeVisible()
  await expect(page.getByRole("link", { name: "Tilføj titel" })).toHaveCount(0)
  if (test.info().project.name === "mobile") {
    await page.getByRole("button", { name: "Åbn menu" }).click()
    const menu = page.getByRole("dialog", { name: "Menu" })
    await expect(menu.getByRole("link", { name: /^Afspilning/ })).toBeVisible()
  }
})

test("long streaming titles stay inside the phone screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  const longTitle = "Phineas and Ferb og den meget, meget lange titel som ikke må skubbe siden ud"
  await page.route("**/api/v1/settings/modules", (route) => route.fulfill({ json: { data: { plex_library: false } } }))
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: {
    live: [],
    history: [playbackSession("long", "Liv", longTitle, 0, { failure_code: "dead_release" })],
    shield: { enabled: true, active: false, live_streams: 0 },
  } } }))
  await page.goto("/")
  await expect(page.getByRole("heading", { name: "Mest sete denne uge" })).toBeVisible()
  await expect(page.locator("ol").getByText(longTitle, { exact: true })).toBeVisible()
  await expect(page.getByText("Problem: Afspilningen fejlede")).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
})

test("the ordinary overview shows streaming data after the last stream ends", async ({ page }) => {
  await mockApi(page)
  const laterStart = new Date(Date.parse(localNoon(0)) + 600_000).toISOString()
  const laterEnd = new Date(Date.parse(laterStart) + 1_800_000).toISOString()
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: {
    live: [],
    history: [
      playbackSession("today-1", "Liv", "Frost"),
      playbackSession("today-2", "Far", "Bluey", 0, { started_at: laterStart, last_activity: laterEnd, ended_at: laterEnd }),
      playbackSession("yesterday", "Mor", "Matador", -1),
    ],
    shield: { enabled: true, active: false, live_streams: 0 },
  } } }))
  await page.route("**/api/v1/system/streaming", (route) => route.fulfill({ json: { data: [
    { profile: "main", premeasure: { started: localNoon(-1), running: false, total: 20, covered: 15, from_library: 3, missing: 5, covered_tonight: 2, first_screen: { films: 20, covered: 15 }, missing_reasons: [], missing_titles: [] }, searches: [] },
    { profile: "kids", premeasure: { started: localNoon(-1), running: false, total: 10, covered: 5, from_library: 1, missing: 5, covered_tonight: 1, first_screen: { films: 10, covered: 5 }, missing_reasons: [], missing_titles: [] }, searches: [] },
  ] } }))
  await page.route("**/api/v1/support/tickets**", (route) => route.fulfill({ json: { data: [
    { id: "t", viewer: "Liv", profile: "kids", title: "Frost", category: "other", message: "", telemetry: {}, status: "open", reply: "", created_at: localNoon(0) },
  ] } }))

  await page.goto("/")
  const summary = page.locator("section").filter({ has: page.getByRole("heading", { name: "Nuvio og Stremio" }) })
  await expect(summary).toBeVisible()
  await expect(summary.getByText("2", { exact: true })).toBeVisible()
  await expect(summary.getByText("3", { exact: true })).toBeVisible()
  await expect(summary.getByRole("img", { name: /Afspilninger de sidste 7 dage/ })).toBeVisible()
  await expect(summary.getByText("Far")).toBeVisible()
  await expect(summary.getByText("Bluey")).toBeVisible()
  await expect(summary.getByRole("link", { name: /Voksen 75 %.*Børn og Unge 50 %/ })).toBeVisible()
  await expect(summary.getByRole("link", { name: /Fejlrapporter.*1 åben/ })).toBeVisible()
  await expect(summary.getByRole("link", { name: /Afspilningsskjold.*Slået til/ })).toBeVisible()
  await expect(page.getByRole("link", { name: "Tilføj titel" }).first()).toBeVisible()
})
