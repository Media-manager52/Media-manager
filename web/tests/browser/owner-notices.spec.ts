import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test.beforeEach(async ({ page }) => {
  await page.route("**/*", (route) => new URL(route.request().url()).hostname === "127.0.0.1" ? route.fallback() : route.abort())
})

test("owner notices are shown at the top of Oversigt in plain Danish", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/notices", (route) => route.fulfill({ json: { data: {
    checked_at: "2026-12-15T12:00:00Z",
    notices: [
      { code: "disk_low", level: "error", title: "Disken er næsten fuld", detail: "Film har kun 7 % plads tilbage. Slet noget, du ikke behøver, eller flyt data til en større disk.", href: "/system/server" },
      { code: "backup_overdue", level: "error", title: "Backup er for gammel", detail: "Den nyeste backup er mere end 26 timer gammel. Gå til System → Backup, og tag en ny backup.", href: "/system/backup" },
    ],
  } } }))
  await page.goto("/")
  const card = page.getByRole("heading", { name: "Værd at vide" })
  await expect(card).toBeVisible()
  await expect(page.getByText("Disken er næsten fuld")).toBeVisible()
  await expect(page.getByText("Film har kun 7 % plads tilbage. Slet noget, du ikke behøver, eller flyt data til en større disk.")).toBeVisible()
  await expect(page.getByRole("link", { name: /Se mere/ }).first()).toHaveAttribute("href", "/system/server")
})

test("stream limit notice links to the setting and stays dismissed per browser", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/notices", (route) => route.fulfill({ json: { data: {
    checked_at: "2026-12-15T12:00:00Z",
    notices: [
      { code: "stream_limit_reached", level: "warning", title: "Grænsen for samtidige afspilninger blev nået", detail: "Der blev afvist 3 afspilninger i de sidste 24 timer, fordi grænsen for samtidige afspilninger blev nået (Liv). Gå til Indstillinger → Stremio og Nuvio for at ændre grænsen.", href: "/indstillinger/stremio" },
    ],
  } } }))
  await page.goto("/")
  const title = page.getByText("Grænsen for samtidige afspilninger blev nået", { exact: true })
  await expect(title).toBeVisible()
  await expect(page.getByText(/3 afspilninger/)).toBeVisible()
  await expect(page.getByRole("link", { name: /Se mere/ })).toHaveAttribute("href", "/indstillinger/stremio")
  await page.getByRole("link", { name: /Se mere/ }).click()
  await expect(page).toHaveURL(/\/indstillinger\/stremio$/)
  await expect(page.getByRole("heading", { name: "Indstillinger" })).toBeVisible()
  await page.goBack()
  await expect(title).toBeVisible()
  await page.getByRole("button", { name: /Skjul/ }).click()
  await expect(title).toHaveCount(0)
  await page.reload()
  await expect(title).toHaveCount(0)
})
