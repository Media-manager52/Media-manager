import AxeBuilder from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

const fixture = (name: string): string =>
  readFileSync(fileURLToPath(new URL(`../fixtures/min-side/${name}.html`, import.meta.url)), "utf8")

const portalUrl = "**/liv-token/min-side"
const addon = "https://stremio.example.test/liv-token/manifest.json"
const minSide = "https://stremio.example.test/liv-token/min-side"

async function servePortal(page: Page, html: string): Promise<void> {
  await page.route(portalUrl, (route) => route.fulfill({ contentType: "text/html; charset=utf-8", body: html }))
}

test.describe("Min side install card at phone width", () => {
  test.use({ viewport: { width: 375, height: 812 } })

  test("shows addresses, copies them, makes no third-party requests and passes axe", async ({ page, context }) => {
    test.skip(test.info().project.name !== "desktop", "the spec sets its own phone viewport")
    await context.grantPermissions(["clipboard-read", "clipboard-write"])
    const requests: string[] = []
    page.on("request", (request) => {
      if (/^https?:/.test(request.url())) requests.push(request.url())
    })
    await page.emulateMedia({ colorScheme: "dark" })
    await servePortal(page, fixture("empty"))
    await page.goto("/liv-token/min-side")

    const card = page.getByRole("region", { name: "Sådan kommer du i gang" })
    await expect(card).toBeVisible()
    for (const step of ["Åbn Nuvio", "Tilføj addon-adressen", "Vælg din profil"]) {
      await expect(card.getByText(step, { exact: true })).toBeVisible()
    }

    const addonBlock = card.locator(".addr-block", { hasText: "Din addon-adresse" })
    const minSideBlock = card.locator(".addr-block", { hasText: "Din Min side-adresse" })
    await expect(addonBlock.getByText(addon, { exact: true })).toBeVisible()
    await expect(minSideBlock.getByText(minSide, { exact: true })).toBeVisible()

    for (const address of [addonBlock.locator(".addr"), minSideBlock.locator(".addr")]) {
      expect(await address.evaluate((node) => getComputedStyle(node).userSelect)).toBe("all")
      const box = await address.boundingBox()
      expect(box?.height ?? 0).toBeGreaterThanOrEqual(40)
    }

    const copyAddon = addonBlock.locator("button.copy")
    await expect(copyAddon).toHaveAccessibleName("Kopiér")
    await copyAddon.click()
    await expect(copyAddon).toHaveText("Kopieret")
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(addon)

    const copyMinSide = minSideBlock.locator("button.copy")
    await expect(copyMinSide).toHaveAccessibleName("Kopiér")
    await copyMinSide.click()
    await expect(copyMinSide).toHaveText("Kopieret")
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(minSide)

    await page.waitForLoadState("networkidle")
    const origin = new URL(page.url()).origin
    expect(requests.filter((url) => !url.startsWith(origin + "/")), "no third-party requests").toEqual([])
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)

    const results = await new AxeBuilder({ page }).analyze()
    expect(results.violations.map((violation) => ({
      id: violation.id,
      nodes: violation.nodes.map((node) => `${node.target.join(" ")}: ${node.failureSummary ?? violation.help}`),
    }))).toEqual([])
  })
})
