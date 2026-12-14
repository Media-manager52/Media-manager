import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("System shows server use and the log with a level filter", async ({ page }) => {
  await mockApi(page)
  let asked = ""
  await page.route("**/api/v1/system/logs**", (route) => {
    asked = new URL(route.request().url()).searchParams.get("level") ?? ""
    return route.fulfill({ json: { data: asked === "ERROR" ? [] : [{ time: new Date().toISOString(), level: "WARN", message: "indexer slow apikey=…" }] } })
  })
  await page.goto("/system/server")
  await expect(page.getByRole("progressbar", { name: "CPU" })).toHaveAttribute("aria-valuenow", "23")
  await expect(page.getByRole("progressbar", { name: "Hukommelse" })).toHaveAttribute("aria-valuenow", "25")
  await expect(page.getByRole("progressbar", { name: "Media Managers data" })).toHaveAttribute("aria-valuenow", "60")
  await page.goto("/system/log")
  await expect(page.getByRole("list", { name: "Loglinjer" })).toContainText("indexer slow apikey=…")
  await page.getByRole("radio", { name: "Fejl" }).click()
  await expect(page.getByText("Ingen linjer.")).toBeVisible()
  expect(asked).toBe("ERROR")
})
