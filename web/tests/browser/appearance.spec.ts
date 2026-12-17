import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

const designs = ["nordisk", "biograf", "redaktionelt"] as const
const themes = ["light", "dark"] as const

test("the three designs can be chosen, persist and keep light/dark separate", async ({ page }) => {
  await mockApi(page)
  await page.goto("/indstillinger/udseende")
  await expect(page.getByRole("heading", { level: 1, name: "Indstillinger" })).toBeVisible()

  const main = page.locator("main")
  await main.getByRole("radio", { name: /^Biografmørkt/ }).click()
  await expect(page.locator("html")).toHaveAttribute("data-design", "biograf")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark")
  expect(await page.evaluate(() => localStorage.getItem("mm-design"))).toBe("biograf")

  await page.reload()
  await expect(page.locator("html")).toHaveAttribute("data-design", "biograf")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark")

  await page.locator("main").getByRole("radio", { name: /^Redaktionelt/ }).click()
  await expect(page.locator("html")).toHaveAttribute("data-design", "redaktionelt")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light")

  await page.locator("main").getByRole("radio", { name: "Mørkt", exact: true }).click()
  await expect(page.locator("html")).toHaveAttribute("data-design", "redaktionelt")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark")

  await page.locator("main").getByRole("radio", { name: /^Nordisk ro/ }).click()
  await expect(page.locator("html")).toHaveAttribute("data-design", "nordisk")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light")
})

test("design radio groups support arrow keys and keep an explicit theme on re-click", async ({ page }) => {
  await mockApi(page)
  await page.goto("/indstillinger/udseende")
  const main = page.locator("main")
  const nordisk = main.getByRole("radio", { name: /^Nordisk ro/ })
  await nordisk.focus()
  await page.keyboard.press("ArrowRight")
  const biograf = main.getByRole("radio", { name: /^Biografmørkt/ })
  await expect(biograf).toBeFocused()
  await expect(page.locator("html")).toHaveAttribute("data-design", "biograf")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark")

  await main.getByRole("radio", { name: "Lyst", exact: true }).click()
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light")
  await biograf.click()
  await expect(page.locator("html")).toHaveAttribute("data-design", "biograf")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light")

  await page.keyboard.press("End")
  await expect(main.getByRole("radio", { name: /^Redaktionelt/ })).toBeFocused()
  await expect(page.locator("html")).toHaveAttribute("data-design", "redaktionelt")
})

test("system theme follows prefers-color-scheme and survives clicking the selected design", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "dark" })
  await mockApi(page)
  await page.goto("/indstillinger/udseende")
  const main = page.locator("main")
  await main.getByRole("radio", { name: /^Redaktionelt/ }).click()
  await main.getByRole("radio", { name: "Følg systemet", exact: true }).click()
  expect(await page.locator("html").getAttribute("data-theme")).toBeNull()
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--bg").trim())).toBe("#201b17")

  await page.emulateMedia({ colorScheme: "light" })
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--bg").trim())).toBe("#f6f1e6")
  await main.getByRole("radio", { name: /^Redaktionelt/ }).click()
  expect(await page.locator("html").getAttribute("data-theme")).toBeNull()
  await expect.poll(() => page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--bg").trim())).toBe("#f6f1e6")
})

test("the mobile menu can switch design with click and arrow keys", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  await page.goto("/")
  await expect(page.getByRole("heading", { level: 1, name: "Oversigt" })).toBeVisible()
  await page.getByRole("button", { name: "Åbn menu" }).click()
  const menu = page.getByRole("dialog", { name: "Menu" })
  const nordisk = menu.getByRole("radio", { name: "Nordisk ro" })
  await nordisk.focus()
  await page.keyboard.press("ArrowRight")
  await expect(menu.getByRole("radio", { name: "Biografmørkt" })).toBeFocused()
  await expect(page.locator("html")).toHaveAttribute("data-design", "biograf")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark")
  await menu.getByRole("radio", { name: "Redaktionelt" }).click()
  await expect(page.locator("html")).toHaveAttribute("data-design", "redaktionelt")
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light")
})

test("each design and brightness has no serious accessibility violations or overflow on mobile", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "explicit viewport")
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  for (const design of designs) {
    for (const theme of themes) {
      await page.goto("/")
      await page.evaluate(([nextDesign, nextTheme]) => {
        localStorage.setItem("mm-design", nextDesign)
        localStorage.setItem("mm-theme", nextTheme)
      }, [design, theme])
      await page.reload()
      await expect(page.getByRole("heading", { level: 1, name: "Oversigt" })).toBeVisible()
      await page.waitForLoadState("networkidle")
      await expect(page.locator("html")).toHaveAttribute("data-design", design)
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme)
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
      expect(overflow, `${design}/${theme}: no horizontal page scroll`).toBeLessThanOrEqual(1)
      const results = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
      const serious = results.violations.filter((violation) => violation.impact === "serious" || violation.impact === "critical")
      expect(serious.map((violation) => `${design}/${theme} ${violation.id}: ${violation.nodes.map((node) => node.target.join(" ")).join(", ")}`)).toEqual([])

      await page.goto("/indstillinger/udseende")
      await expect(page.getByRole("heading", { level: 1, name: "Indstillinger" })).toBeVisible()
      await page.waitForLoadState("networkidle")
      const settingsOverflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
      expect(settingsOverflow, `${design}/${theme} indstillinger: no horizontal page scroll`).toBeLessThanOrEqual(1)
      const settingsResults = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
      const settingsSerious = settingsResults.violations.filter((violation) => violation.impact === "serious" || violation.impact === "critical")
      expect(settingsSerious.map((violation) => `${design}/${theme} indstillinger ${violation.id}: ${violation.nodes.map((node) => node.target.join(" ")).join(", ")}`)).toEqual([])
    }
  }
})

test("the three designs change the desktop layout, not only the colours", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "explicit viewport")
  await page.setViewportSize({ width: 1280, height: 900 })
  await mockApi(page)
  const setAppearance = async (design: string, theme: string) => {
    await page.goto("/")
    await page.evaluate(([d, t]) => {
      localStorage.setItem("mm-design", d)
      localStorage.setItem("mm-theme", t)
    }, [design, theme])
    await page.reload()
    await expect(page.getByRole("heading", { level: 1, name: "Oversigt" })).toBeVisible()
    await page.waitForLoadState("networkidle")
  }

  await setAppearance("nordisk", "light")
  const sidebar = await page.locator("header.mm-header").boundingBox()
  expect(sidebar?.width).toBeCloseTo(225, 0)
  expect(await page.locator("main.mm-main").evaluate((el) => getComputedStyle(el).marginLeft)).toBe("225px")
  expect(await page.locator(".mm-main-nav .mm-nav-icon").first().evaluate((el) => getComputedStyle(el).display)).not.toBe("none")
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)

  await setAppearance("biograf", "dark")
  const hero = page.locator(".mm-overview-header")
  expect(await hero.evaluate((el) => getComputedStyle(el).backgroundImage)).toContain("scene-cinema.svg")
  expect((await hero.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(300)
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  const biografAxe = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
  expect(biografAxe.violations.filter((v) => v.impact === "serious" || v.impact === "critical")).toEqual([])

  await setAppearance("redaktionelt", "light")
  expect(await page.locator("header.mm-header").evaluate((el) => getComputedStyle(el).position)).toBe("relative")
  expect(await page.locator(".mm-brand-mark").evaluate((el) => getComputedStyle(el).display)).toBe("none")
  expect(await page.locator(".mm-page-header").evaluate((el) => getComputedStyle(el).borderBottomStyle)).toBe("double")
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
  const editorialAxe = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa"]).analyze()
  expect(editorialAxe.violations.filter((v) => v.impact === "serious" || v.impact === "critical")).toEqual([])
})
