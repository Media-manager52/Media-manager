import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("the Stremio page shows the install address when the addon runs", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, version: "3.12.3", manifest_url: "https://stremio.example.test/secret-token/manifest.json", configure_url: "https://stremio.example.test/secret-token/configure" } } }))
  await page.goto("/indstillinger/stremio")
  await expect(page.getByLabel("Adresse til at installere tilføjelsen")).toHaveValue("https://stremio.example.test/secret-token/manifest.json")
  await expect(page.getByRole("link", { name: "Åbn i Stremio" })).toHaveAttribute("href", "stremio://stremio.example.test/secret-token/manifest.json")
  await expect(page.getByText("Børneprofil")).toHaveCount(0)
})

test("the Stremio page explains how to turn the addon on", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: false } } }))
  await page.goto("/indstillinger/stremio")
  await expect(page.getByText("Tilføjelsen til Stremio og Nuvio er slået fra")).toBeVisible()
  await expect(page.getByText("STREMIO_ENABLED=true")).toBeVisible()
})
