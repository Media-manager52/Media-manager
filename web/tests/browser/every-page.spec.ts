import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

// Main menu from web/src/components/shell.tsx plus the settings and system
// sub-pages handled by the router (web/src/routes.tsx).
const pages = [
  "/",
  "/afspilning",
  "/fejlrapporter",
  "/kataloger",
  "/klargoering",
  "/bibliotek",
  "/bibliotek?type=film",
  "/bibliotek?type=serier",
  "/bibliotek/mangler",
  "/bibliotek/filer",
  "/bibliotek/samlinger",
  "/tilfoej",
  "/kalender",
  "/handling",
  "/anmodninger",
  "/arbejde",
  "/lister",
  "/fejl",
  "/kilder",
  "/indstillinger",
  "/system",
  "/kom-i-gang",
  "/indstillinger/profiler",
  "/indstillinger/biblioteker",
  "/indstillinger/seerr",
  "/indstillinger/moduler",
  "/indstillinger/notifikationer",
  "/indstillinger/forbindelser",
  "/indstillinger/usenet-servere",
  "/indstillinger/overtag",
  "/system/altmount",
  "/system/koe",
  "/system/backup",
  "/system/reparationer",
  "/system/aktivitet",
  "/system/server",
  "/system/opgaver",
  "/system/log",
]

for (const path of pages) {
  test(`${path} renders its main heading without errors`, async ({ page }) => {
    const consoleErrors: string[] = []
    page.on("console", (message) => {
      if (message.type() === "error") consoleErrors.push(message.text())
    })
    page.on("pageerror", (error) => consoleErrors.push(error.message))
    await mockApi(page)
    await page.goto(path)
    await expect(page.getByRole("heading", { level: 1 }).first()).toBeVisible()
    await page.waitForLoadState("networkidle")
    await expect(page.getByText("Noget gik galt")).toHaveCount(0)
    expect(consoleErrors).toEqual([])
  })
}

test("a crashing page shows the card and the menu still opens the next page", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/errors**", (route) => route.fulfill({ json: { data: { entries: "broken", areas: {}, total: 0 } } }))
  await page.goto("/fejl")
  await expect(page.getByRole("heading", { name: "Noget gik galt på denne side" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Prøv igen" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Tilbage til forsiden" })).toBeVisible()
  const menuButton = page.getByRole("button", { name: "Åbn menu" })
  if (await menuButton.isVisible()) await menuButton.click()
  const menu = page.getByRole("navigation", { name: "Hovedmenu" })
  const drift = menu.getByRole("button", { name: "Drift" })
  if (await drift.isVisible()) await drift.click()
  await menu.getByRole("link", { name: "System", exact: true }).click()
  await expect(page.getByRole("heading", { level: 1, name: "System" })).toBeVisible()
  await expect(page.getByText("Noget gik galt på denne side")).toHaveCount(0)
})
