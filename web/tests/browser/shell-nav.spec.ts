import { expect, test } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

test("desktop dropdowns close on Escape and outside click and highlight the active route", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "the top navigation dropdowns are the desktop layout")
  await mockApi(page)
  await page.goto("/")
  const menu = page.getByRole("navigation", { name: "Hovedmenu" })
  const drift = menu.getByRole("button", { name: "Drift" })
  await expect(drift).toHaveAttribute("aria-haspopup", "true")
  await expect(drift).toHaveAttribute("aria-expanded", "false")

  await drift.click()
  await expect(drift).toHaveAttribute("aria-expanded", "true")
  await expect(menu.getByRole("link", { name: "System", exact: true })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(drift).toHaveAttribute("aria-expanded", "false")
  await expect(menu.getByRole("link", { name: "System", exact: true })).toHaveCount(0)
  await expect(drift).toBeFocused()

  await drift.click()
  await expect(drift).toHaveAttribute("aria-expanded", "true")
  await page.getByRole("heading", { level: 1, name: "Oversigt" }).click()
  await expect(drift).toHaveAttribute("aria-expanded", "false")

  await drift.click()
  await menu.getByRole("link", { name: "System", exact: true }).click()
  await expect(page).toHaveURL(/\/system$/)
  await expect(drift).toHaveClass(/font-semibold/)
  await expect(menu.getByRole("link", { name: "Indstillinger" })).not.toHaveClass(/font-semibold/)
})

test("the mobile menu panel groups every route and keeps badges", async ({ page }) => {
  test.skip(test.info().project.name !== "mobile", "the full menu panel is the mobile layout")
  await mockApi(page)
  await page.goto("/")
  await page.getByRole("button", { name: "Åbn menu" }).click()
  const dialog = page.getByRole("dialog", { name: "Menu" })
  const menu = dialog.getByRole("navigation", { name: "Hovedmenu" })
  for (const group of ["Bibliotek", "Opgaver", "Drift"]) await expect(menu.getByText(group, { exact: true })).toBeVisible()
  for (const label of [
    "Oversigt", "Afspilning", "Fejlrapporter", "Kataloger", "Klargøring",
    "Alle titler", "Film", "Serier", "Find manglende", "Filer", "Titelsamlinger", "Tilføj", "Kalender",
    "Kræver handling", "Anmodninger", "Arbejde", "Lister",
    "Fejllog", "Kilder", "Indstillinger", "System", "Kom i gang",
  ]) {
    await expect(menu.getByRole("link", { name: new RegExp(`^${label}`) })).toBeVisible()
  }
  await expect(menu.getByRole("link", { name: /^Kræver handling/ })).toContainText("1")
  await menu.getByRole("link", { name: "Lister" }).click()
  await expect(page).toHaveURL(/\/lister$/)
  await expect(dialog).toBeHidden()
})

test("the phone menu and the search never cover each other", async ({ page }) => {
  test.skip(test.info().project.name !== "mobile", "both open from the phone's top bar")
  await mockApi(page)
  await page.goto("/")
  const menu = page.getByRole("dialog", { name: "Menu" })
  await page.getByRole("button", { name: "Søg i dine titler" }).click()
  await expect(page.getByRole("searchbox", { name: "Søg i dine titler" })).toBeVisible()
  await page.getByRole("button", { name: "Åbn menu" }).click()
  await expect(menu).toBeVisible()
  await expect(page.getByRole("searchbox", { name: "Søg i dine titler" })).toHaveCount(0)
  await page.getByRole("button", { name: "Søg i dine titler" }).click()
  await expect(menu).toBeHidden()
  // Ready to type in: the closing menu must not take the focus back.
  await expect(page.getByRole("searchbox", { name: "Søg i dine titler" })).toBeFocused()
})

for (const design of ["nordisk", "biograf", "redaktionelt"]) {
  for (const width of [1024, 1440]) {
    test(`search results are readable and clickable beside the field (${design}, ${width} px)`, async ({ page }) => {
      test.skip(test.info().project.name !== "desktop", "the phone has its own search bar")
      await page.setViewportSize({ width, height: 720 })
      await page.addInitScript((value) => localStorage.setItem("mm-design", value), design)
      await mockApi(page)
      await page.goto("/")
      await expect(page.locator("html")).toHaveAttribute("data-design", design)
      const field = page.getByRole("searchbox", { name: "Søg i dine titler" })
      await field.fill("Testf")
      const titles = page.getByRole("list", { name: "Fundne titler" })
      const found = titles.getByRole("link", { name: /Testfilmen/ })
      await expect(found).toBeVisible()
      const box = await titles.locator("..").boundingBox()
      expect(box, "the results have a place").not.toBeNull()
      expect(box!.width).toBeGreaterThanOrEqual(300)
      expect(box!.x).toBeGreaterThanOrEqual(0)
      expect(box!.x + box!.width).toBeLessThanOrEqual(width)
      expect(box!.y).toBeGreaterThanOrEqual(0)
      expect(box!.y + box!.height).toBeLessThanOrEqual(720)
      // A pressed result must not take the focus: losing it closes the results before the click.
      await found.hover()
      await page.mouse.down()
      await expect(field).toBeFocused()
      await page.mouse.up()
      await expect(page).toHaveURL(new RegExp(`/bibliotek/${ids.movie}$`))
      // The keys belong to the page now: "/" jumps to the field again.
      await expect(field).not.toBeFocused()
    })
  }
}

test("the chosen tab is in view on a phone", async ({ page }) => {
  test.skip(test.info().project.name !== "mobile", "all tabs fit on a computer")
  await mockApi(page)
  const system = page.getByRole("navigation", { name: "System" })
  await page.goto("/system/papirkurv")
  await expect(system.getByRole("link", { name: "Papirkurv" })).toBeInViewport({ ratio: 1 })
  await system.getByRole("link", { name: "Reparationer" }).click()
  await expect(system.getByRole("link", { name: "Reparationer" })).toBeInViewport({ ratio: 1 })
  await page.goto("/system")
  await expect(system.getByRole("link", { name: "Status" })).toBeInViewport({ ratio: 1 })
  // Without the Plex library two tabs before this one go away once the setting is read.
  let answer = () => {}
  await page.route("**/api/v1/settings/modules", async (route) => {
    await new Promise<void>((resolve) => { answer = resolve })
    return route.fulfill({ json: { data: { plex_library: false } } })
  })
  const settings = page.getByRole("navigation", { name: "Indstillinger" })
  for (const [path, label] of [["notifikationer", "Notifikationer"], ["moduler", "Moduler"]] as const) {
    await page.goto(`/indstillinger/${path}`)
    await expect(settings.getByRole("link", { name: "Biblioteker" })).toHaveCount(1)
    answer()
    await expect(settings.getByRole("link", { name: "Biblioteker" })).toHaveCount(0)
    await expect(settings.getByRole("link", { name: label })).toBeInViewport({ ratio: 1 })
  }
})

test("a search result chosen with the keyboard is always in view", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "a phone has no arrow keys")
  // Room for two or three of the results only.
  await page.setViewportSize({ width: 1280, height: 260 })
  await mockApi(page)
  await page.route("**/api/v1/media?*", (route) => route.fulfill({ json: { data: Array.from({ length: 6 }, (_, index) => ({ id: `t${index}`, kind: "movie", title: `Titel ${index + 1}`, year: 2020 + index, identities: [] })) } }))
  await page.goto("/")
  const field = page.getByRole("searchbox", { name: "Søg i dine titler" })
  await expect(field).toBeVisible()
  await page.keyboard.press("/")
  await expect(field).toBeFocused()
  await field.fill("Titel")
  const results = page.getByRole("list", { name: "Fundne titler" })
  await expect(results.getByRole("listitem")).toHaveCount(6)
  for (let index = 1; index <= 6; index++) {
    await field.press("ArrowDown")
    await expect(results.getByRole("link", { name: `Titel ${index}` })).toBeInViewport({ ratio: 0.9 })
  }
  await field.press("ArrowUp")
  await field.press("ArrowUp")
  await expect(results.getByRole("link", { name: "Titel 4" })).toBeInViewport({ ratio: 0.9 })
  await field.press("Enter")
  await expect(page).toHaveURL(/\/bibliotek\/t3$/)
})
