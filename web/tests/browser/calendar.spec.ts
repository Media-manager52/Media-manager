import AxeBuilder from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"

import { ids, mockApi, recentDay, type MockCalendarEntry } from "./mock-api"

const episode = (overrides: Partial<MockCalendarEntry> & { episode: number; air_date?: string }): MockCalendarEntry => ({
  media_id: ids.series, media_kind: "series", media_title: "Testserien", workflow_id: ids.season,
  variant: `season:2:episode:${overrides.episode}`, season: 2, monitored: true, workflow_state: "waiting",
  ...overrides,
})

const entries: MockCalendarEntry[] = [
  episode({ episode: 1, episode_title: "I går afsnit", air_date: recentDay(-1), workflow_state: "plex_confirmed" }),
  episode({ episode: 2, episode_title: "I dag afsnit", air_date: recentDay(0), workflow_state: "waiting" }),
  episode({ episode: 3, episode_title: "I morgen afsnit", air_date: recentDay(1), workflow_state: "waiting" }),
  episode({ episode: 4, episode_title: "Senere afsnit", air_date: recentDay(3), workflow_state: "downloading" }),
]

async function expectNoHorizontalScroll(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
}

test("shows the month's episodes and switches between all, upcoming and last week", async ({ page }) => {
  await mockApi(page, { calendar: entries })
  await page.goto("/kalender")
  await expect(page.getByRole("heading", { level: 1, name: "Kalender" })).toBeVisible()
  const views = page.getByRole("radiogroup", { name: "Vis afsnit" })
  await expect(views.getByRole("radio", { name: /^Alle/ })).toContainText("4")
  await expect(views.getByRole("radio", { name: /^Kommer/ })).toContainText("3")
  await expect(views.getByRole("radio", { name: /^Seneste uge/ })).toContainText("1")
  await expect(page.getByRole("link", { name: /I går afsnit/ })).toContainText("I Plex")
  await expect(page.getByRole("link", { name: /I dag afsnit/ })).toBeVisible()
  await expect(page.getByText("I dag", { exact: true })).toBeVisible()
  await expect(page.getByRole("link", { name: /I morgen afsnit/ })).toContainText("Kommer")
  await expect(page.getByText("I morgen", { exact: true })).toBeVisible()
  await expect(page.getByRole("link", { name: /Senere afsnit/ })).toContainText("Henter")

  await views.getByRole("radio", { name: /^Seneste uge/ }).click()
  await expect(page.getByRole("link", { name: /I går afsnit/ })).toBeVisible()
  await expect(page.getByRole("link", { name: /I dag afsnit/ })).toHaveCount(0)
  await expect(page.getByRole("link", { name: /Senere afsnit/ })).toHaveCount(0)

  await views.getByRole("radio", { name: /^Kommer/ }).click()
  await expect(page.getByRole("link", { name: /I går afsnit/ })).toHaveCount(0)
  await expect(page.getByRole("link", { name: /I dag afsnit/ })).toBeVisible()
  await expect(page.getByRole("link", { name: /Senere afsnit/ })).toBeVisible()
})

test("an empty month shows the empty state without filters", async ({ page }) => {
  await mockApi(page, { calendar: [] })
  await page.goto("/kalender")
  await expect(page.getByText("Ingen afsnit i kalenderen", { exact: true })).toBeVisible()
  await expect(page.getByText("Når du følger serier med kommende eller nylige afsnit, vises de her.")).toBeVisible()
  await expect(page.getByRole("radiogroup", { name: "Vis afsnit" })).toHaveCount(0)
  await expect(page.getByRole("searchbox", { name: "Søg i kalenderen" })).toHaveCount(0)
})

test("an episode without air time is left out while dated episodes still show", async ({ page }) => {
  const errors: string[] = []
  page.on("pageerror", (error) => errors.push(error.message))
  await mockApi(page, { calendar: [
    episode({ episode: 1, episode_title: "Uden tid", air_date: undefined }),
    episode({ episode: 2, episode_title: "Tom tid", air_date: "" }),
    episode({ episode: 3, episode_title: "Kun dato", air_date: recentDay(2) }),
  ] })
  await page.goto("/kalender")
  await expect(page.getByRole("link", { name: /Kun dato/ })).toBeVisible()
  await expect(page.getByRole("link", { name: /Uden tid|Tom tid/ })).toHaveCount(0)
  expect(errors).toEqual([])
})

test("Klargør til i aften asks the server even when Plex has no episode tonight", async ({ page }) => {
  await mockApi(page, { calendar: [
    episode({ episode: 1, episode_title: "I morgen afsnit", air_date: recentDay(1) }),
    episode({ episode: 2, episode_title: "Senere afsnit", air_date: recentDay(3) }),
  ] })
  let asked = 0
  await page.route("**/api/v1/system/streaming/premeasure/tonight", (route) => {
    asked++
    return route.fulfill({ json: { data: { status: "nothing_tonight", queued: 0 } } })
  })
  await page.goto("/kalender")
  // The button follows the viewers' own lists, which this page does not know.
  await page.getByRole("button", { name: "Klargør til i aften" }).click()
  await expect(page.getByRole("status")).toContainText("Ingen serier fra jeres Min liste sendes i aften")
  expect(asked).toBe(1)
})

test("Klargør til i aften is hidden when the streaming addon is off", async ({ page }) => {
  await mockApi(page, { calendar: entries })
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: false, shared_links_enabled: false } } }))
  const addon = page.waitForResponse("**/api/v1/settings/stremio")
  await page.goto("/kalender")
  await expect(page.getByRole("link", { name: /I dag afsnit/ })).toBeVisible()
  await addon
  await expect(page.getByRole("button", { name: "Klargør til i aften" })).toHaveCount(0)
})

test.describe("phone 390x844", () => {
  test.use({ viewport: { width: 390, height: 844 } })

  test("Klargør til i aften shows busy then a plain-Danish result and passes axe", async ({ page }) => {
    await mockApi(page, { calendar: entries })
    let finish!: () => void
    const gate = new Promise<void>((resolve) => { finish = resolve })
    await page.route("**/api/v1/system/streaming/premeasure/tonight", async (route) => {
      await gate
      await route.fulfill({ json: { data: { status: "queued", queued: 2 } } })
    })
    await page.goto("/kalender")
    const button = page.getByRole("button", { name: "Klargør til i aften" })
    await expect(button).toBeEnabled()
    await button.click()
    await expect(button).toBeDisabled()
    await expect(page.getByRole("status")).toContainText("Klargør til i aften")
    const axeBusy = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
    expect(axeBusy.violations).toEqual([])
    finish()
    await expect(page.getByRole("status")).toContainText("2 titler sat i gang")
    await expect(button).toBeEnabled()
    await expectNoHorizontalScroll(page)
    const axeDone = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
    expect(axeDone.violations).toEqual([])
  })

  test("the calendar fits without horizontal scrolling", async ({ page }) => {
    await mockApi(page, { calendar: entries })
    await page.goto("/kalender")
    await expect(page.getByRole("heading", { level: 1, name: "Kalender" })).toBeVisible()
    await expect(page.getByRole("link", { name: /Senere afsnit/ })).toBeVisible()
    await expectNoHorizontalScroll(page)
    await page.getByRole("radio", { name: /^Kommer/ }).click()
    await expectNoHorizontalScroll(page)
    await page.getByRole("radio", { name: /^Seneste uge/ }).click()
    await expectNoHorizontalScroll(page)
  })
})
