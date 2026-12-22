import AxeBuilder from "@axe-core/playwright"
import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Katalogstudie renames, hides and moves rows, checks, saves and restores", async ({ page }) => {
  const writes = await mockApi(page)
  const config = { libraries: [
    { id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære", home: true, sort: "popularity" }, { id: "b", name: "Nye" }] },
    { id: "serier", name: "Serier", type: "series", rows: [{ id: "c", name: "Danske serier" }] },
  ] }
  let follows = true
  await page.route("**/api/v1/system/catalogs/main/**", async (route) => {
    const url = new URL(route.request().url())
    const method = route.request().method()
    if (method === "GET") return route.fulfill({ json: { data: { profile: "main", config, follows_builtin: follows, versions: follows ? [] : [{ id: "v1", note: "Test", created_at: new Date().toISOString() }] } } })
    const body = route.request().postData() ? route.request().postDataJSON() : null
    writes.push({ method, path: url.pathname, body })
    if (url.pathname.endsWith("/lint")) return route.fulfill({ json: { data: { lint: { errors: [], warnings: [{ code: "catalog_rows_overlap", rows: [{ id: "b", name: "Nye", library: "Film" }, { id: "a", name: "Populære", library: "Film" }], percent: 85 }], rows: 2 } } } })
    if (method === "PUT") follows = false
    if (url.pathname.endsWith("/builtin")) follows = true
    return route.fulfill({ json: { data: { lint: { errors: [], warnings: [], rows: 2 } } } })
  })
  await page.goto("/kataloger/studie")
  await expect(page.getByText("Indbyggede indstillinger", { exact: true })).toBeVisible()
  await page.getByLabel("Navn på rækken Nye").fill("Nye film")
  await page.getByRole("button", { name: "Flyt rækken Nye film op" }).click()
  await page.getByRole("listitem").filter({ has: page.getByLabel("Navn på rækken Populære") }).getByLabel("Vises").uncheck()
  await page.getByRole("button", { name: "Flyt Serier op" }).click()
  await page.getByRole("button", { name: "Tjek" }).click()
  await expect(page.getByText(/næsten de samme titler/)).toBeVisible()
  await page.getByLabel(/Hvad har du ændret/).fill("Nye film først")
  await page.getByRole("button", { name: "Gem og byg kataloget" }).click()
  await expect.poll(() => writes.find((w) => w.method === "PUT")).toBeTruthy()
  const saved = writes.find((w) => w.method === "PUT")!.body as { config: typeof config; note: string }
  expect(saved.note).toBe("Nye film først")
  expect(saved.config.libraries.map((l) => l.id)).toEqual(["serier", "film"])
  expect(saved.config.libraries[1].rows).toEqual([{ id: "b", name: "Nye film" }, { id: "a", name: "Populære", home: true, sort: "popularity", enabled: false }])
  await expect(page.getByText("Egne indstillinger")).toBeVisible()
  await page.getByRole("button", { name: "Brug de indbyggede igen" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Brug de indbyggede" }).click()
  await expect.poll(() => writes.at(-1)?.path).toBe("/api/v1/system/catalogs/main/config/builtin")
  await expect(page.getByText("Indbyggede indstillinger", { exact: true })).toBeVisible()
})

test("Katalogstudie checks automatically before saving and shows warnings without blocking the save", async ({ page }) => {
  const writes = await mockApi(page)
  const config = { libraries: [
    { id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære", home: true }, { id: "b", name: "Nye" }] },
  ] }
  const calls: string[] = []
  await page.route("**/api/v1/system/catalogs/main/**", async (route) => {
    const url = new URL(route.request().url())
    const method = route.request().method()
    if (method === "GET") return route.fulfill({ json: { data: { profile: "main", config, follows_builtin: true, versions: [] } } })
    const body = route.request().postData() ? route.request().postDataJSON() : null
    writes.push({ method, path: url.pathname, body })
    calls.push(`${method} ${url.pathname}`)
    if (url.pathname.endsWith("/lint")) return route.fulfill({ json: { data: { lint: { errors: [], rows: 2, warnings: [
      { code: "catalog_rows_overlap", rows: [{ id: "a", name: "Populære", library: "Film" }, { id: "b", name: "Nye", library: "Film" }], percent: 75 },
      { code: "catalog_row_too_few", rows: [{ id: "b", name: "Nye", library: "Film" }], count: 3, limit: 5 },
      { code: "catalog_row_duplicate_name", rows: [{ id: "a", name: "Populære", library: "Film" }, { id: "c", name: "Populære", library: "Film" }], count: 2 },
    ] } } } })
    if (method === "PUT") return route.fulfill({ json: { data: { lint: { errors: [], warnings: [], rows: 2 } } } })
    return route.fulfill({ status: 404, json: { error: { code: "not_found", message: `unexpected ${method} ${url.pathname}` } } })
  })
  await page.goto("/kataloger/studie")
  await page.getByLabel("Navn på rækken Nye").fill("Nye film")
  await page.getByRole("button", { name: "Gem og byg kataloget" }).click()
  await expect.poll(() => calls).toEqual([
    "POST /api/v1/system/catalogs/main/lint",
    "PUT /api/v1/system/catalogs/main/config",
  ])
  await expect(page.getByText("3 advarsler", { exact: true })).toBeVisible()
  await expect(page.getByText('Rækkerne "Film · Populære" og "Film · Nye" viser næsten de samme titler (75 % af titlerne går igen).', { exact: true })).toBeVisible()
  await expect(page.getByText('Rækken "Film · Nye" viser kun 3 titler (færre end 5).', { exact: true })).toBeVisible()
  await expect(page.getByText('Biblioteket "Film" har 2 rækker med samme navn: "Populære".', { exact: true })).toBeVisible()
  await expect(page.getByText("Advarsler forhindrer dig ikke i at gemme. Tjekket bruger kataloget fra den seneste bygning.", { exact: true })).toBeVisible()
  const saved = writes.find((write) => write.method === "PUT")
  expect((saved?.body as { config: typeof config }).config.libraries[0].rows[1].name).toBe("Nye film")
})

test("Katalogstudie shows the first twelve posters of a row before saving", async ({ page }) => {
  await mockApi(page)
  const titles = Array.from({ length: 12 }, (_, index) => ({ name: `Film ${index + 1}`, poster: `https://poster.example/${index + 1}.jpg`, year: "2025" }))
  const seen: Array<{ config?: unknown; row_id?: string }> = []
  await page.route("**/api/v1/system/catalogs/main/preview", async (route) => {
    seen.push(route.request().postDataJSON())
    return route.fulfill({ json: { data: { id: "a", name: "Populære", title_count: 30, titles } } })
  })
  await page.goto("/kataloger/studie")
  await page.getByLabel("Navn på rækken Populære").fill("Populære film")
  await page.getByRole("listitem").filter({ has: page.getByLabel("Navn på rækken Populære film") }).getByRole("button", { name: "Vis eksempel" }).click()
  const dialog = page.getByRole("dialog", { name: "Eksempel: Populære film" })
  await expect(dialog).toContainText("Viser 12 af 30 titler.")
  await expect(dialog.getByRole("img", { name: "Film 1", exact: true })).toBeVisible()
  await expect(dialog.getByRole("listitem")).toHaveCount(12)
  expect(seen[0]?.row_id).toBe("a")
  expect(seen[0]?.config).toEqual({ libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære film" }] }] })
})

test("Katalogstudie restores an earlier version after confirmation", async ({ page }) => {
  const writes = await mockApi(page)
  const current = { libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "new", name: "Ny række" }] }] }
  const earlier = { libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "old", name: "Gammel række" }] }] }
  let config = current
  await page.route("**/api/v1/system/catalogs/main/**", async (route) => {
    const method = route.request().method()
    const path = new URL(route.request().url()).pathname
    if (method === "GET") return route.fulfill({ json: { data: { profile: "main", config, follows_builtin: false, versions: config === current ? [{ id: "v1", note: "Før redigeringen", created_at: "2026-12-14T10:00:00Z" }] : [] } } })
    writes.push({ method, path, body: route.request().postData() ? route.request().postDataJSON() : null })
    if (path.endsWith("/versions/v1/restore")) {
      config = earlier
      return route.fulfill({ json: { data: { lint: { errors: [], warnings: [], rows: 1 } } } })
    }
    return route.fulfill({ status: 404, json: { error: { code: "not_found", message: `unexpected ${method} ${path}` } } })
  })
  await page.goto("/kataloger/studie")
  await expect(page.getByLabel("Navn på rækken Ny række")).toHaveValue("Ny række")
  await page.getByRole("listitem").filter({ hasText: "Før redigeringen" }).getByRole("button", { name: "Gendan" }).click()
  const dialog = page.getByRole("dialog", { name: "Gendan versionen?" })
  await expect(dialog).toContainText("De nuværende gemmes som en tidligere version")
  await dialog.getByRole("button", { name: "Gendan" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/system/catalogs/main/versions/v1/restore", body: null })
  await expect(page.getByLabel("Navn på rækken Gammel række")).toHaveValue("Gammel række")
  await expect(page.getByText("Ingen tidligere versioner endnu.")).toBeVisible()
})

test("Katalogstudie reorders rows, saves, reloads and sees the new order", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "the spec sets its own phone viewport")
  await page.setViewportSize({ width: 390, height: 844 })
  const writes = await mockApi(page)
  let config = { libraries: [
    { id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære" }, { id: "b", name: "Nye" }] },
  ] }
  await page.route("**/api/v1/system/catalogs/main/**", async (route) => {
    const url = new URL(route.request().url())
    const method = route.request().method()
    if (method === "GET") return route.fulfill({ json: { data: { profile: "main", config, follows_builtin: false, running: false, versions: [] } } })
    const body = route.request().postData() ? route.request().postDataJSON() : null
    writes.push({ method, path: url.pathname, body })
    if (url.pathname.endsWith("/lint")) return route.fulfill({ json: { data: { lint: { errors: [], warnings: [], rows: 2 } } } })
    if (method === "PUT") {
      config = (body as { config: typeof config }).config
      return route.fulfill({ json: { data: { lint: { errors: [], warnings: [], rows: 2 } } } })
    }
    return route.fulfill({ status: 404, json: { error: { code: "not_found", message: `unexpected ${method} ${url.pathname}` } } })
  })
  await page.goto("/kataloger/studie")
  const rowNames = () => page.locator('input[aria-label^="Navn på rækken"]').evaluateAll((inputs) => inputs.map((input) => (input as HTMLInputElement).value))
  await expect.poll(rowNames).toEqual(["Populære", "Nye"])
  await expect(page.getByRole("button", { name: "Flyt rækken Populære op" })).toBeDisabled()
  await expect(page.getByRole("button", { name: "Flyt rækken Nye ned" })).toBeDisabled()

  // Moving changes the draft only; cancelling puts the saved order back.
  await page.getByRole("button", { name: "Flyt rækken Nye op" }).click()
  await expect(page.getByRole("status").filter({ hasText: "Flyttet op" })).toBeVisible()
  await expect.poll(rowNames).toEqual(["Nye", "Populære"])
  await page.getByRole("button", { name: "Fortryd ændringer" }).click()
  await expect.poll(rowNames).toEqual(["Populære", "Nye"])
  expect(writes.some((write) => write.method === "PUT")).toBe(false)

  // Keyboard users can activate the same button and the status message is announced.
  const moveUp = page.getByRole("button", { name: "Flyt rækken Nye op" })
  await moveUp.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("status").filter({ hasText: "Flyttet op" }).last()).toBeVisible()
  await expect.poll(rowNames).toEqual(["Nye", "Populære"])
  await page.getByRole("button", { name: "Gem og byg kataloget" }).click()
  await expect.poll(() => writes.find((write) => write.method === "PUT")).toBeTruthy()
  const saved = writes.find((write) => write.method === "PUT")!.body as { config: typeof config }
  expect(saved.config.libraries[0].rows.map((row) => row.id)).toEqual(["b", "a"])

  await page.reload()
  await expect.poll(rowNames).toEqual(["Nye", "Populære"])
  await page.waitForLoadState("networkidle")
  const results = await new AxeBuilder({ page }).analyze()
  expect(results.violations.map((violation) => violation.id)).toEqual([])
})

test("Katalogstudie disables the reorder controls while a build is running", async ({ page }) => {
  await mockApi(page)
  const config = { libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære" }, { id: "b", name: "Nye" }] }] }
  let running = true
  await page.clock.install()
  await page.route("**/api/v1/system/catalogs?*", (route) => route.fulfill({ json: { data: [{ profile: "main", mdblist: false, outcome: "installed", running, log: [], shrunk: {}, rows: [] }] } }))
  await page.route("**/api/v1/system/catalogs/main/config", (route) => route.fulfill({ json: { data: { profile: "main", config, follows_builtin: false, running, versions: [] } } }))
  await page.goto("/kataloger/studie")
  await expect(page.getByLabel("Navn på rækken Populære")).toBeVisible()
  for (const name of ["Flyt rækken Populære op", "Flyt rækken Nye op", "Flyt rækken Populære ned", "Flyt rækken Nye ned", "Flyt Film op", "Flyt Film ned"]) {
    await expect(page.getByRole("button", { name })).toBeDisabled()
  }
  // The settings were read while the build ran, and are not read again.
  running = false
  await page.clock.runFor(6_000)
  await expect(page.getByRole("button", { name: "Flyt rækken Nye op" })).toBeEnabled()
})

test("Katalogstudie keeps unsaved changes when the owner comes back to the tab", async ({ page }) => {
  await page.clock.install()
  await mockApi(page)
  let reads = 0
  await page.route("**/api/v1/system/catalogs/main/config", (route) => {
    reads++
    return route.fulfill({ json: { data: { profile: "main", config: { libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "b", name: "Nye" }] }] }, follows_builtin: true, versions: [] } } })
  })
  await page.goto("/kataloger/studie")
  await page.getByLabel("Navn på rækken Nye").fill("Nye film")
  // Away long enough for every answer on the page to be old.
  await page.clock.fastForward(60_000)
  const refreshed = page.waitForResponse("**/api/v1/settings/stremio")
  await page.evaluate(() => window.dispatchEvent(new Event("visibilitychange")))
  await refreshed
  await page.waitForLoadState("networkidle")
  await expect(page.getByLabel("Navn på rækken Nye film")).toHaveValue("Nye film")
  expect(reads).toBe(1)
})

test("Katalogstudie never shows an old answer that a new one is about to replace", async ({ page }) => {
  await page.clock.install()
  await mockApi(page)
  let reads = 0
  let answer = () => {}
  await page.route("**/api/v1/system/catalogs/*/config", async (route) => {
    const profile = new URL(route.request().url()).pathname.split("/").at(-2)
    if (profile === "main" && ++reads === 2) await new Promise<void>((resolve) => { answer = resolve })
    return route.fulfill({ json: { data: { profile, config: { libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "b", name: profile === "main" ? "Nye" : "Nye for børn" }] }] }, follows_builtin: true, versions: [] } } })
  })
  await page.goto("/kataloger/studie")
  await expect(page.getByLabel("Navn på rækken Nye", { exact: true })).toBeVisible()
  await page.getByText("Børn og Unge", { exact: true }).click()
  await expect(page.getByLabel("Navn på rækken Nye for børn")).toBeVisible()
  await page.clock.fastForward(60_000)
  await page.getByText("Voksen", { exact: true }).click()
  await expect.poll(() => reads).toBe(2)
  // A change typed into the old answer would be gone a moment later.
  await expect(page.getByLabel(/^Navn på rækken/)).toHaveCount(0)
  answer()
  await expect(page.getByLabel("Navn på rækken Nye", { exact: true })).toBeVisible()
})

test("Katalogstudie offers no children's catalog without a children's profile", async ({ page }) => {
  await mockApi(page)
  await page.goto("/kataloger/studie")
  await expect(page.getByRole("radio", { name: "Børn og Unge" })).toBeVisible()
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, shared_links_enabled: true, manifest_url: "https://stremio.example.test/t/manifest.json" } } }))
  await page.reload()
  await expect(page.getByLabel("Navn på rækken Populære")).toBeVisible()
  await expect(page.getByRole("radio", { name: "Børn og Unge" })).toHaveCount(0)
  // Chosen before the page knew that there is no such profile.
  let answer = () => {}
  await page.route("**/api/v1/settings/stremio", async (route) => {
    await new Promise<void>((resolve) => { answer = resolve })
    return route.fulfill({ json: { data: { enabled: true, shared_links_enabled: true, manifest_url: "https://stremio.example.test/t/manifest.json" } } })
  })
  await page.reload()
  await page.getByText("Børn og Unge", { exact: true }).click()
  const back = page.waitForRequest("**/api/v1/system/catalogs/main/config")
  answer()
  await back
  await expect(page.getByLabel("Navn på rækken Populære")).toBeVisible()
  await expect(page.getByRole("radio", { name: "Børn og Unge" })).toHaveCount(0)
})
