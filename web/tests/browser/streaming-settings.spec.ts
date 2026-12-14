import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Måling og klargøring changes addon settings on the website", async ({ page }) => {
  const writes = await mockApi(page)
  let settings = { playback_shield: true, saved: false, profiles: { main: { measure_on_open: true, premeasure_at: "03:45" }, kids: { measure_on_open: false, premeasure_at: "05:30" } } }
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, manifest_url: "https://stremio.example.test/t/manifest.json" } } }))
  await page.route("**/api/v1/settings/streaming", async (route) => {
    if (route.request().method() === "PUT") {
      const body = route.request().postDataJSON()
      writes.push({ method: "PUT", path: "/api/v1/settings/streaming", body })
      settings = { ...body, saved: true }
    }
    return route.fulfill({ json: { data: settings } })
  })
  await page.goto("/indstillinger/stremio")
  await expect(page.getByText("Serverens standardindstillinger bruges")).toBeVisible()
  await page.getByRole("switch", { name: "Afspilningsskjold" }).click()
  await page.getByLabel("Gør klar om natten").nth(1).fill("04:15")
  await page.getByRole("button", { name: "Slå fra" }).first().click()
  await page.getByRole("button", { name: "Gem", exact: true }).click()
  await expect.poll(() => writes.at(-1)?.body).toEqual({ playback_shield: false, profiles: { main: { measure_on_open: true, premeasure_at: "" }, kids: { measure_on_open: false, premeasure_at: "04:15" } } })
  await expect(page.getByText("Dine egne indstillinger bruges.")).toBeVisible()
})
