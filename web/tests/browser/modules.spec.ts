import { expect, test } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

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
  const tabs = page.getByRole("navigation", { name: "Indstillinger" })
  for (const hidden of ["Biblioteker", "Seerr-regler", "Overtag bibliotek"]) {
    await expect(tabs.getByRole("link", { name: hidden })).toHaveCount(0)
  }
  for (const shown of ["Kvalitetsprofiler", "Notifikationer", "Forbindelser", "Usenet-servere", "Stremio og Nuvio", "Moduler"]) {
    await expect(tabs.getByRole("link", { name: shown })).toBeVisible()
  }
  // A hidden page still opens from a direct link, and a hidden settings tab shows the fallback.
  await page.goto("/handling")
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible()
  await page.goto("/indstillinger/biblioteker")
  await expect(page.getByRole("heading", { level: 1, name: "Indstillinger" })).toBeVisible()
  await expect(page.getByText("Ukendt indstillingsside")).toBeVisible()
  await expect(page.getByText("Vælg en fane ovenfor.")).toBeVisible()
  // The search dropdown only offers titles while the library module is off.
  await page.goto("/")
  const field = page.getByRole("searchbox", { name: "Søg i dine titler" })
  await field.fill("Testf")
  await expect(page.getByRole("list", { name: "Fundne titler" }).getByRole("link", { name: /Testfilmen/ })).toBeVisible()
  await expect(page.getByRole("link", { name: "Se alle i biblioteket" })).toHaveCount(0)
  await expect(page.getByRole("link", { name: /som ny titel/ })).toHaveCount(0)
  await field.press("ArrowDown")
  await field.press("Enter")
  await expect(page).toHaveURL(new RegExp(`/bibliotek/${ids.movie}$`))
})
