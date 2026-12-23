import { expect, test } from "@playwright/test"

import { mockApi, type MockStremioViewer } from "./mock-api"

test("a person can be added with Voksen, Unge or Børn profile and switched between them", async ({ page }) => {
  const writes = await mockApi(page)
  await page.goto("/indstillinger/stremio")
  const form = page.locator("form")
  await expect(form.getByLabel("Profil")).toHaveValue("main")
  await expect(form.getByLabel("Profil").locator("option")).toHaveText(["Voksen", "Unge", "Børn"])

  await page.getByLabel("Navn").fill("Mor")
  await form.getByLabel("Profil").selectOption("main")
  await page.getByRole("button", { name: "Tilføj person" }).click()
  await expect(page.getByRole("listitem").filter({ hasText: "Mor" })).toContainText("Voksenprofil")
  expect(writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers", body: { name: "Mor", profile: "main" } })

  await page.getByLabel("Navn").fill("Liv")
  await form.getByLabel("Profil").selectOption("teen")
  await page.getByRole("button", { name: "Tilføj person" }).click()
  await expect(page.getByRole("listitem").filter({ hasText: "Liv" })).toContainText("Ungeprofil")
  expect(writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers", body: { name: "Liv", profile: "teen" } })

  await page.getByLabel("Navn").fill("Bo")
  await form.getByLabel("Profil").selectOption("kids")
  await page.getByRole("button", { name: "Tilføj person" }).click()
  await expect(page.getByRole("listitem").filter({ hasText: "Bo" })).toContainText("Børneprofil (uden Unge)")
  expect(writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers", body: { name: "Bo", profile: "kids" } })

  const liv = page.getByRole("listitem").filter({ hasText: "Liv" })
  const toggle = page.getByRole("button", { name: "Indstillinger for Liv" })
  await expect(toggle).toHaveAttribute("aria-expanded", "false")
  await toggle.click()
  await expect(toggle).toHaveAttribute("aria-expanded", "true")
  const profile = page.getByLabel("Profil for Liv")
  await expect(profile.locator("option")).toHaveText(["Unge", "Børn"])
  await profile.selectOption("kids")
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PATCH", path: "/api/v1/settings/stremio/viewers/Liv", body: { profile: "kids" } })
  await expect(liv).toContainText("Børneprofil (uden Unge)")
  await profile.selectOption("teen")
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PATCH", path: "/api/v1/settings/stremio/viewers/Liv", body: { profile: "teen" } })
  await expect(liv).toContainText("Ungeprofil")
})

test("a guest pass can be created with an end date", async ({ page }) => {
  const writes = await mockApi(page)
  await page.goto("/indstillinger/stremio")
  await page.getByLabel("Navn").fill("Gæst")
  await page.locator("form").getByLabel("Adgang").selectOption("48")
  await page.getByRole("button", { name: "Tilføj person" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers", body: { name: "Gæst", profile: "main", expires_in_hours: 48 } })
  const row = page.getByRole("listitem").filter({ hasText: "Gæst" })
  await expect(row).toContainText("Gæstepas til")
  await expect(row).not.toContainText("Gæstepas udløbet")
  await page.getByRole("button", { name: "Indstillinger for Gæst" }).click()
  await expect(page.getByLabel("Forlæng Gæsts adgang")).toBeVisible()
})

test("a new address needs confirmation and replaces both the install address and the Min side link", async ({ page }) => {
  const oldPortal = "https://stremio.example.test/old/min-side"
  const old: MockStremioViewer = {
    name: "Thor", profile: "main",
    manifest_url: "https://stremio.example.test/old/manifest.json",
    portal_url: oldPortal,
    created_at: "2026-12-14T10:00:00Z",
  }
  const writes = await mockApi(page, { stremioViewers: [old] })
  await page.goto("/indstillinger/stremio")
  const row = page.getByRole("listitem").filter({ hasText: "Thor" })
  await expect(row.getByRole("link", { name: "Min side for Thor" })).toHaveAttribute("href", oldPortal)

  await page.getByRole("button", { name: "Indstillinger for Thor" }).click()
  await page.getByRole("button", { name: "Ny adresse til Thor" }).click()
  const dialog = page.getByRole("dialog", { name: "Ny adresse til Thor?" })
  await expect(dialog).toContainText("Den nuværende adresse holder op med at virke med det samme.")
  await dialog.getByRole("button", { name: "Fortryd" }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes).toHaveLength(0)
  await expect(row.getByRole("link", { name: "Min side for Thor" })).toHaveAttribute("href", oldPortal)

  await page.getByRole("button", { name: "Ny adresse til Thor" }).click()
  await dialog.getByRole("button", { name: "Lav ny adresse" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers/Thor/rotate", body: null })
  await expect(dialog).toHaveCount(0)
  await expect(row.getByRole("link", { name: "Min side for Thor" })).toHaveAttribute("href", "https://stremio.example.test/new/min-side")
  await page.getByRole("button", { name: "Vis Thors adresse" }).click()
  await expect(page.getByLabel("Thors personlige adresse")).toHaveValue("https://stremio.example.test/new/manifest.json")
})

test("the Min side link can be copied", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  const portal = "https://stremio.example.test/liv/min-side"
  const viewer: MockStremioViewer = {
    name: "Liv", profile: "kids",
    manifest_url: "https://stremio.example.test/liv/manifest.json",
    portal_url: portal,
    created_at: "2026-12-14T10:00:00Z",
  }
  await mockApi(page, { stremioViewers: [viewer] })
  await page.goto("/indstillinger/stremio")
  await expect(page.getByRole("link", { name: "Min side for Liv" })).toHaveAttribute("href", portal)
  await page.getByRole("button", { name: "Indstillinger for Liv" }).click()
  await page.getByRole("button", { name: "Kopiér Livs Min side-link" }).click()
  await expect(page.getByRole("status").filter({ hasText: "Livs Min side-link er kopieret." })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(portal)
})

test("a person whose saved address cannot be read gets a new one with one button", async ({ page }) => {
  const viewer: MockStremioViewer = { name: "Mor", profile: "main", manifest_url: "", portal_url: "", created_at: "2026-12-01T00:00:00Z", needs_new_address: true }
  const writes = await mockApi(page, { stremioViewers: [viewer] })
  await page.goto("/indstillinger/stremio")
  const row = page.getByRole("listitem").filter({ hasText: "Mor" })
  await expect(row).toContainText("Skal have en ny adresse")
  await expect(page.getByRole("alert").filter({ hasText: "secret-encryption.key" })).toBeVisible()
  await expect(row.getByRole("button", { name: "Kopiér adresse" })).toHaveCount(0)
  await row.getByRole("button", { name: "Indstillinger for Mor" }).click()
  await expect(row.getByRole("button", { name: "Vis Mors adresse" })).toHaveCount(0)
  await row.getByRole("button", { name: "Lav ny adresse" }).click()
  await page.getByRole("dialog").getByRole("button", { name: /adresse/i }).click()
  await expect.poll(() => writes.at(-1)?.path).toBe("/api/v1/settings/stremio/viewers/Mor/rotate")
  await expect(row).not.toContainText("Skal have en ny adresse")
  await expect(row.getByRole("button", { name: "Kopiér adresse" })).toBeVisible()
})
