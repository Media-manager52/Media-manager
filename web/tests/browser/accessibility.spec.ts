import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

const pages: Array<[string, string]> = [
  ["/", "Oversigt"],
  ["/afspilning", "Afspilning"],
  ["/klargoering", "Klargøring"],
]

const viewports = [
  { name: "desktop", width: 1280, height: 720 },
  { name: "390x844", width: 390, height: 844 },
]

for (const viewport of viewports) {
  for (const [path, heading] of pages) {
    test(`${path} has no serious axe violations in dark theme at ${viewport.name}`, async ({ page }) => {
      test.skip(test.info().project.name !== "desktop", "explicit desktop and 390x844 viewports")

      await page.setViewportSize({ width: viewport.width, height: viewport.height })
      await page.emulateMedia({ colorScheme: "dark" })

      const errors: string[] = []
      page.on("pageerror", (error) => errors.push(error.message))
      page.on("console", (message) => {
        if (message.type() === "error") errors.push(`${message.text()} ${message.location().url}`.trim())
      })

      await mockApi(page)
      await page.goto(path)
      await expect(page.getByRole("heading", { level: 1, name: heading })).toBeVisible()
      await page.waitForLoadState("networkidle")

      expect(errors).toEqual([])
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
      expect(overflow, "no horizontal page scroll").toBeLessThanOrEqual(1)

      const results = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
      const serious = results.violations.filter((violation) => violation.impact === "serious" || violation.impact === "critical")
      expect(serious.map((violation) => `${violation.id}: ${violation.nodes.map((node) => node.target.join(" ")).join(", ")}`)).toEqual([])
    })
  }
}
