import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Nyt i Media Manager explains new features once and stays closed", async ({ page }) => {
  await mockApi(page)
  await page.goto("/")
  const card = page.getByRole("heading", { name: "Nyt i Media Manager" })
  await expect(card).toBeVisible()
  await expect(page.getByRole("link", { name: /Fejlrapporter Folk kan melde/ })).toHaveAttribute("href", "/fejlrapporter")
  await page.getByRole("button", { name: "Luk nyheder" }).click()
  await expect(card).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole("heading", { name: "Oversigt" })).toBeVisible()
  await expect(card).toHaveCount(0)
})
