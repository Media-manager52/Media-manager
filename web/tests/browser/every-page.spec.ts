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
