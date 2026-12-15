import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Oversigt viser den seneste uges afspilninger og fejl", async ({ page }) => {
  await mockApi(page)
  await page.goto("/")

  const card = page.getByRole("region", { name: "Den seneste uge" })
  await expect(card).toBeVisible()

  const plays = card.locator("dl > div").filter({ has: page.locator("dt", { hasText: /^Afspilninger$/ }) })
  await expect(plays).toContainText("12")
  await expect(card.locator("dl > div", { hasText: "Timer set" })).toContainText("7 t")

  const failures = card.locator("dl > div", { hasText: "Fejlede afspilninger" })
  await expect(failures).toContainText("3")
  await expect(failures).toContainText("2 × Ukendt årsag")

  const reports = card.locator("dl > div", { hasText: "Fejlrapporter" })
  await expect(reports).toContainText("4")
  await expect(reports).toContainText("2 klaret automatisk")

  const top = card.getByRole("list", { name: "Mest sete titler" })
  await expect(top).toContainText("Testfilmen")
  await expect(top).toContainText("5")
})
