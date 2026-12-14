import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("turning the Plex module off hides its pages from the menu", async ({ page }) => {
  const writes = await mockApi(page)
  let modules = { plex_library: true }
  await page.route("**/api/v1/settings/modules", async (route) => {
    if (route.request().method() === "PATCH") {
      modules = route.request().postDataJSON()
      writes.push({ method: "PATCH", path: "/api/v1/settings/modules", body: modules })
    }
    return route.fulfill({ json: { data: modules } })
  })
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto("/indstillinger/moduler")
  const menu = page.getByRole("navigation", { name: "Hovedmenu" })
  await expect(menu.getByRole("link", { name: "Kræver handling" })).toBeVisible()
  const toggle = page.getByRole("switch", { name: "Plex og bibliotek" })
  await expect(toggle).toHaveAttribute("aria-checked", "true")
  await toggle.click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PATCH", path: "/api/v1/settings/modules", body: { plex_library: false } })
  await expect(toggle).toHaveAttribute("aria-checked", "false")
  for (const hidden of ["Kræver handling", "Alle titler", "Tilføj", "Lister"]) {
    await expect(menu.getByRole("link", { name: hidden, exact: true })).toHaveCount(0)
  }
  for (const shown of ["Afspilning", "Fejlrapporter", "Kataloger", "Indstillinger"]) {
    await expect(menu.getByRole("link", { name: shown })).toBeVisible()
  }
  // A hidden page still opens from a direct link.
  await page.goto("/handling")
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible()
})
