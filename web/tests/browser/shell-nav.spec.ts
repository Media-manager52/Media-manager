import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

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
