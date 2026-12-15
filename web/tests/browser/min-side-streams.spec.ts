import { expect, test, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

const fixture = (name: string): string =>
  readFileSync(fileURLToPath(new URL(`../fixtures/min-side/${name}.html`, import.meta.url)), "utf8")

const portalUrl = "**/liv-token/min-side"

async function servePortal(page: Page, html: string): Promise<void> {
  await page.route(portalUrl, (route) => route.fulfill({ contentType: "text/html; charset=utf-8", body: html }))
}

test("Min side lists own active streams and stops one after confirm", async ({ page }) => {
  const streams = fixture("streams")
  const empty = fixture("empty")
  const posted: URLSearchParams[] = []
  await page.route(portalUrl, (route) => {
    if (route.request().method() === "POST") {
      posted.push(new URLSearchParams(route.request().postData() ?? ""))
      return route.fulfill({ contentType: "text/html; charset=utf-8", body: empty })
    }
    return route.fulfill({ contentType: "text/html; charset=utf-8", body: streams })
  })
  await page.goto("/liv-token/min-side")

  await expect(page.getByRole("heading", { name: "Du ser lige nu" })).toBeVisible()
  await expect(page.getByText("2 af 2 i brug")).toBeVisible()
  const row = page.locator("li", { hasText: "Bluey" }).first()
  await expect(row.getByText("Nuvio")).toBeVisible()
  await expect(row.getByText("I gang i 8 min")).toBeVisible()

  await row.locator("summary", { hasText: "Stop" }).click()
  await expect(row.getByText("Er du sikker på, at du vil stoppe Bluey?")).toBeVisible()
  await row.getByRole("button", { name: "Ja, stop" }).click()

  await expect(page.getByText("Ingen er i gang.")).toBeVisible()
  expect(posted).toHaveLength(1)
  expect(posted[0].get("action")).toBe("stream_stop")
  expect(posted[0].get("session")).toBe("live-1")
})

test("Min side shows the empty state when nothing is playing", async ({ page }) => {
  await servePortal(page, fixture("empty"))
  await page.goto("/liv-token/min-side")

  await expect(page.getByRole("heading", { name: "Du ser lige nu" })).toBeVisible()
  await expect(page.getByText("Ingen er i gang.")).toBeVisible()
  await expect(page.getByText("Stop")).toHaveCount(0)
})
