import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("System → Opgaver pauses and resumes a background lane with one tap", async ({ page }) => {
  const writes = await mockApi(page)
  await page.goto("/system/opgaver")

  const night = page.getByRole("switch", { name: "Nattekørsel" })
  const nightLane = page.getByRole("listitem").filter({ hasText: "Nattekørsel" })
  await expect(night).toHaveAttribute("aria-checked", "true")
  await expect(nightLane).toContainText("Kører")

  await night.click()
  await expect(night).toHaveAttribute("aria-checked", "false")
  await expect(nightLane).toContainText("Sat på pause")
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PATCH", path: "/api/v1/system/lanes/premeasure", body: { paused: true } })

  await night.click()
  await expect(night).toHaveAttribute("aria-checked", "true")
  await expect(nightLane).toContainText("Kører")
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PATCH", path: "/api/v1/system/lanes/premeasure", body: { paused: false } })

  await expect(page.getByText("Backup, beskeder og oprydning af databasen kan aldrig sættes på pause.")).toBeVisible()
  await expect(page.getByRole("switch", { name: "Backup" })).toHaveCount(0)
  await expect(page.getByRole("switch", { name: "Udforskning af udgaver" })).toBeVisible()
  await expect(page.getByRole("switch", { name: "Katalogbygning" })).toBeVisible()
})
