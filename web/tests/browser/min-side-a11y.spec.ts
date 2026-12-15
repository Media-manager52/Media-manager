import AxeBuilder from "@axe-core/playwright"
import { expect, test, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

const fixture = (name: string): string =>
  readFileSync(fileURLToPath(new URL(`../fixtures/min-side/${name}.html`, import.meta.url)), "utf8")

const portalUrl = "**/liv-token/min-side"

async function servePortal(page: Page, html: string): Promise<void> {
  await page.route(portalUrl, (route) => route.fulfill({ contentType: "text/html; charset=utf-8", body: html }))
}

async function smallTargets(page: Page): Promise<string[]> {
  return await page.evaluate(() => {
    const selector = 'a[href], button, input, select, textarea, summary, [role="button"]'
    const found = new Set<string>()
    for (const node of Array.from(document.querySelectorAll<HTMLElement>(selector))) {
      if (node.closest(".sr-only") || node.closest('[aria-hidden="true"]')) continue
      const style = getComputedStyle(node)
      if (style.display === "none" || style.visibility === "hidden" || style.pointerEvents === "none" || node.getClientRects().length === 0) continue
      if (node.tagName === "A" && node.closest("p") && style.display === "inline") continue
      const rect = node.getBoundingClientRect()
      if (rect.width === 0 || rect.height === 0) continue
      if (rect.width < 39.5 || rect.height < 39.5) {
        const name = (node.getAttribute("aria-label") || node.textContent || "").trim().replace(/\s+/g, " ").slice(0, 40)
        found.add(`${node.tagName.toLowerCase()} "${name}" ${Math.round(rect.width)}x${Math.round(rect.height)}`)
      }
    }
    return [...found]
  })
}

const states = [
  { name: "empty history", file: "empty", ready: "Du har ikke set noget de sidste 30 dage." },
  { name: "some history", file: "history", ready: "Så langt kom du:" },
  { name: "a stream playing", file: "playing", ready: "Fortsæt hvor du slap" },
  { name: "an open report form", file: "history", ready: "Så langt kom du:", openForm: true },
]

const viewports: Array<[string, { width: number; height: number }]> = [
  ["1280x720", { width: 1280, height: 720 }],
  ["390x844", { width: 390, height: 844 }],
]

for (const [viewportName, viewport] of viewports) {
  test.describe(`Min side ${viewportName}`, () => {
    test.use({ viewport })

    for (const state of states) {
      test(`${state.name} passes axe at ${viewportName}`, async ({ page }) => {
        test.skip(test.info().project.name !== "desktop", "the spec sets its own desktop and phone viewports")
        await page.emulateMedia({ colorScheme: "dark" })
        await servePortal(page, fixture(state.file))
        await page.goto("/liv-token/min-side")
        await expect(page.getByRole("heading", { level: 1, name: "Hej Liv" })).toBeVisible()
        await expect(page.getByText(state.ready).first()).toBeVisible()
        if (state.openForm) {
          const details = page.locator("details", { has: page.locator("summary", { hasText: "Rapportér et problem" }) }).first()
          await details.locator("summary").click()
          await expect(details.getByLabel("Hvad var galt?")).toBeVisible()
          await expect(details.getByLabel("Vil du fortælle mere? (valgfrit)")).toBeVisible()
        }
        await page.waitForLoadState("networkidle")

        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
        expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
        expect(await smallTargets(page), "tap targets are at least 40x40").toEqual([])

        const results = await new AxeBuilder({ page }).analyze()
        expect(results.violations.map((violation) => ({
          id: violation.id,
          nodes: violation.nodes.map((node) => `${node.target.join(" ")}: ${node.failureSummary ?? violation.help}`),
        }))).toEqual([])
      })
    }
  })
}

test.describe("Min side phone keyboard report flow", () => {
  test.use({ viewport: { width: 390, height: 844 } })

  test("keyboard-only path opens, submits and closes 'Rapportér et problem'", async ({ page }) => {
    test.skip(test.info().project.name !== "desktop", "the spec sets its own phone viewport")
    const history = fixture("history")
    const posted: URLSearchParams[] = []
    await page.route(portalUrl, (route) => {
      if (route.request().method() === "POST") {
        posted.push(new URLSearchParams(route.request().postData() ?? ""))
        const confirmed = history.replace("<main>", '<main><p class="ok" role="status">Tak! Vi har fået din besked om Frost.</p>')
        return route.fulfill({ contentType: "text/html; charset=utf-8", body: confirmed })
      }
      return route.fulfill({ contentType: "text/html; charset=utf-8", body: history })
    })
    await page.goto("/liv-token/min-side")

    const details = page.locator("details", { has: page.locator("summary", { hasText: "Rapportér et problem" }) }).first()
    const summary = details.locator("summary")
    for (let presses = 0; presses < 100; presses++) {
      if (await summary.evaluate((element) => element === document.activeElement)) break
      await page.keyboard.press("Tab")
    }
    await expect(summary).toBeFocused()
    await page.keyboard.press("Enter")
    await expect(details).toHaveAttribute("open", "")

    await page.keyboard.press("Tab")
    const category = details.locator("select")
    await expect(category).toBeFocused()
    const initial = await category.inputValue()
    await page.keyboard.press("ArrowDown")
    await expect.poll(() => category.inputValue()).not.toBe(initial)
    const chosen = await category.inputValue()

    await page.keyboard.press("Tab")
    const message = details.locator("textarea")
    await expect(message).toBeFocused()
    await page.keyboard.type("Kun engelsk")

    await page.keyboard.press("Tab")
    const send = details.getByRole("button", { name: "Send" })
    await expect(send).toBeFocused()
    await page.keyboard.press("Enter")

    await expect(page.getByRole("status")).toHaveText("Tak! Vi har fået din besked om Frost.")
    expect(posted).toHaveLength(1)
    expect(posted[0].get("action")).toBe("report")
    expect(posted[0].get("session")).toBe("rec-1")
    expect(posted[0].get("category")).toBe(chosen)
    expect(posted[0].get("message")).toBe("Kun engelsk")
    await expect(page.locator("details[open]")).toHaveCount(0)
    await expect(page.locator("details").first().locator("form")).toBeHidden()
  })
})
