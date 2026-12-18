import { expect, test } from "@playwright/test"

import { mockApi, mockPlayback, recentDay } from "./mock-api"

const live = {
  id: "kids|Liv|usenet/1", viewer: "Liv", profile: "kids", kind: "series", title: "Phineas and Ferb", year: 2007, season: 1, episode: 2,
  source: "Usenet", quality: "1080p", size_bytes: 1000, position_bytes: 400, bytes_sent: 400, bits_per_second: 8_000_000, state: "playing",
  device: "Android-afspiller (Nuvio/Stremio)", address: "203.0.113.5", started_at: new Date(Date.now() - 600_000).toISOString(), last_activity: new Date().toISOString(),
}
const finished = { ...live, id: "main||usenet/2", viewer: "", profile: "main", kind: "movie", title: "Marty Supreme", season: undefined, episode: undefined, state: "stopped", ended_at: new Date().toISOString() }

test("Afspilning shows who watches what, live and lately", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [live], history: [finished] } } }))
  await page.goto("/system/afspilning")
  const card = page.getByRole("article", { name: "Liv ser Phineas and Ferb" })
  await expect(card).toBeVisible()
  await expect(card.getByText("2007 · S1 E2")).toBeVisible()
  await expect(card.getByText("Spiller", { exact: true })).toBeVisible()
  await expect(card.getByText("8,0 Mbit/s", { exact: true })).toBeVisible()
  await expect(card.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "40")
  const explanation = card.getByRole("region", { name: "Sådan går afspilningen" })
  await expect(explanation).toContainText("Liv ser Phineas and Ferb (S1 E2) i 1080p fra Usenet.")
  await expect(explanation).toContainText("Senest målte overførselshastighed var 8,0 Mbit/s.")
  await expect(explanation).toContainText("Afspilleren er nået cirka 40 % ind i filen.")
  await expect(explanation).toContainText("Afspilningen kører, og serveren har sendt data for nylig.")
  const row = page.getByRole("list", { name: "Seneste afspilninger" }).getByRole("listitem").filter({ hasText: "Marty Supreme" })
  await expect(row).toBeVisible()
  await expect(row).toContainText("Voksen (fælles link)")
  const overview = page.getByRole("group", { name: "Hvem har set hvad" })
  await expect(overview.getByRole("list", { name: "Liv har set" })).toContainText("Phineas and Ferb")
  await expect(overview.getByRole("list", { name: "Liv har set" })).toContainText("Ser nu")
  await expect(overview.getByRole("list", { name: "Voksen (fælles link) har set" })).toContainText("Marty Supreme")
})

test("Afspilning is in the main menu with live count and supports clearing shared-link history", async ({ page }) => {
  test.skip(test.info().project.name !== "desktop", "tests desktop sidebar live badge and cleanup")
  const writes = await mockApi(page)
  let historyRows = [
    finished,
    { ...live, id: "kids|Liv|usenet/3", state: "stopped", title: "Frost", season: undefined, episode: undefined, ended_at: new Date().toISOString() },
  ]
  await page.route("**/api/v1/system/playback**", async (route) => {
    if (route.request().method() === "DELETE") {
      writes.push({ method: "DELETE", path: new URL(route.request().url()).pathname, body: null })
      historyRows = historyRows.filter((item) => item.viewer !== "")
      return route.fulfill({ json: { data: { removed: 1 } } })
    }
    return route.fulfill({ json: { data: { live: [live], history: historyRows } } })
  })
  await page.goto("/")
  const menu = page.getByRole("navigation", { name: "Hovedmenu" })
  const navLink = menu.getByRole("link", { name: /^Afspilning/ })
  await expect(navLink).toContainText("1")
  await navLink.click()
  await expect(page).toHaveURL(/\/afspilning$/)
  await expect(page.getByRole("heading", { level: 1, name: "Afspilning" })).toBeVisible()
  await page.getByRole("button", { name: "Ryd fælles-link historik" }).click()
  const dialog = page.getByRole("dialog", { name: "Ryd fælles-link historik" })
  await dialog.getByRole("button", { name: "Ryd fælles-link poster" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "DELETE", path: "/api/v1/system/playback/shared-history", body: null })
  const recent = page.getByRole("list", { name: "Seneste afspilninger" })
  await expect(recent.getByRole("listitem").filter({ hasText: "Marty Supreme" })).toHaveCount(0)
  await expect(recent.getByRole("listitem").filter({ hasText: "Frost" })).toBeVisible()
})

test("the overview shows who watches right now and hides when nobody does", async ({ page }) => {
  await mockApi(page)
  let sessions = [live]
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: sessions, history: [] } } }))
  await page.goto("/")
  await expect(page.getByRole("heading", { name: "1 ser lige nu" })).toBeVisible()
  sessions = []
  await page.reload()
  await expect(page.getByRole("heading", { name: /ser lige nu/ })).toHaveCount(0)
})

test("people get their own address under Stremio og Nuvio", async ({ page }) => {
  const writes = await mockApi(page)
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, version: "3.12.3", manifest_url: "https://stremio.example.test/t/manifest.json", kids_manifest_url: "https://stremio.example.test/k/manifest.json" } } }))
  const viewers: Array<{ name: string; profile: string; manifest_url: string; created_at: string }> = []
  await page.route("**/api/v1/settings/stremio/viewers", async (route) => {
    if (route.request().method() === "POST") {
      const body = JSON.parse(route.request().postData() ?? "{}")
      writes.push({ method: "POST", path: "/api/v1/settings/stremio/viewers", body })
      viewers.push({ ...body, manifest_url: "https://stremio.example.test/v/manifest.json", created_at: new Date().toISOString() })
      return route.fulfill({ status: 201, json: { data: viewers[viewers.length - 1] } })
    }
    return route.fulfill({ json: { data: viewers } })
  })
  await page.goto("/indstillinger/stremio")
  await page.getByLabel("Navn").fill("Liv")
  await page.locator("form").getByLabel("Profil").selectOption("kids")
  await page.getByRole("button", { name: "Tilføj person" }).click()
  await expect(page.getByRole("listitem").filter({ hasText: "Liv" })).toContainText("Børneprofil")
  expect(writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers", body: { name: "Liv", profile: "kids" } })
})

test("stream, profile and address settings survive a reload; TV choices live on Min side", async ({ page }) => {
  const writes = await mockApi(page)
  const viewer = { name: "Liv", profile: "kids", device: "mobile", dolby_vision: "no", language: "danish_audio", portal_url: "https://stremio.example.test/v/min-side", manifest_url: "https://stremio.example.test/v/manifest.json", created_at: "2026-12-05T00:00:00Z" }
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, manifest_url: "https://stremio.example.test/t/manifest.json" } } }))
  await page.route("**/api/v1/settings/stremio/viewers**", (route) => {
    if (route.request().method() === "PATCH") {
      const body = route.request().postDataJSON()
      writes.push({ method: "PATCH", path: new URL(route.request().url()).pathname, body })
      Object.assign(viewer, body)
      return route.fulfill({ json: { data: viewer } })
    }
    return route.fulfill({ json: { data: [viewer] } })
  })
  await page.goto("/indstillinger/stremio")
  const openSettings = () => page.getByRole("button", { name: "Indstillinger for Liv" }).click()
  await openSettings()
  await expect(page.getByText("Hver person vælger selv skærm, sprog og Dolby Vision på sin egen Min side.")).toBeVisible()
  await expect(page.getByLabel("Enhed for Liv")).toHaveCount(0)
  await expect(page.getByLabel("Kan Livs tv vise Dolby Vision?")).toHaveCount(0)
  await expect(page.getByRole("link", { name: "Min side for Liv" })).toHaveAttribute("href", viewer.portal_url)
  const limit = page.getByLabel("Samtidige streams for Liv")
  await expect(limit).toHaveValue("0")
  await expect(limit.locator("option")).toHaveText(["Ubegrænset", "1", "2", "3", "4", "5"])
  await limit.selectOption("2")
  await expect.poll(() => writes.at(-1)?.body).toEqual({ max_concurrent_streams: 2 })
  await page.reload()
  await openSettings()
  await expect(limit).toHaveValue("2")
  await limit.selectOption("0")
  await expect.poll(() => writes.at(-1)?.body).toEqual({ max_concurrent_streams: 0 })

  await page.getByRole("button", { name: "Vis Livs adresse" }).click()
  await expect(page.getByLabel("Livs personlige adresse")).toHaveValue("https://stremio.example.test/v/manifest.json")
  const profile = page.getByLabel("Profil for Liv")
  await expect(profile).toHaveValue("kids")
  await expect(page.getByRole("listitem").filter({ hasText: "Liv" })).toContainText("Børneprofil (uden Unge)")
  await profile.selectOption("teen")
  await expect.poll(() => writes.at(-1)?.body).toEqual({ profile: "teen" })
  await page.reload()
  await openSettings()
  await expect(profile).toHaveValue("teen")
  await expect(page.getByRole("listitem").filter({ hasText: "Liv" })).toContainText("Ungeprofil")
})

test("a person can be renamed without a new address", async ({ page }) => {
  const writes = await mockApi(page)
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, manifest_url: "https://stremio.example.test/t/manifest.json" } } }))
  await page.route("**/api/v1/settings/stremio/viewers**", async (route) => {
    if (route.request().method() === "PATCH") {
      writes.push({ method: "PATCH", path: new URL(route.request().url()).pathname, body: JSON.parse(route.request().postData() ?? "{}") })
      return route.fulfill({ json: { data: { name: "Mor", profile: "main", manifest_url: "https://stremio.example.test/v/manifest.json", created_at: "2026-12-05T00:00:00Z" } } })
    }
    return route.fulfill({ json: { data: [{ name: "Main 1", profile: "main", manifest_url: "https://stremio.example.test/v/manifest.json", created_at: "2026-12-05T00:00:00Z" }] } })
  })
  await page.goto("/indstillinger/stremio")
  await page.getByRole("button", { name: "Indstillinger for Main 1" }).click()
  await page.getByRole("button", { name: "Omdøb Main 1" }).click()
  const dialog = page.getByRole("dialog", { name: "Omdøb Main 1" })
  await dialog.getByLabel("Nyt navn").fill("Mor")
  await dialog.getByRole("button", { name: "Gem navn" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PATCH", path: "/api/v1/settings/stremio/viewers/Main%201", body: { name: "Mor" } })
})

test("shared Stremio addresses can be turned off once everyone has a personal address", async ({ page }) => {
  const writes = await mockApi(page)
  let sharedEnabled = true
  await page.route("**/api/v1/settings/stremio", async (route) => {
    if (route.request().method() === "PATCH") {
      const body = JSON.parse(route.request().postData() ?? "{}")
      writes.push({ method: "PATCH", path: "/api/v1/settings/stremio", body })
      sharedEnabled = Boolean(body.shared_links_enabled)
    }
    return route.fulfill({ json: { data: { enabled: true, shared_links_enabled: sharedEnabled, manifest_url: "https://stremio.example.test/t/manifest.json" } } })
  })
  await page.route("**/api/v1/settings/stremio/viewers", (route) => route.fulfill({ json: { data: [] } }))
  await page.goto("/indstillinger/stremio")
  await page.getByRole("button", { name: "Slå fælles adresser fra" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PATCH", path: "/api/v1/settings/stremio", body: { shared_links_enabled: false } })
  await expect(page.getByText("Slået fra", { exact: true })).toBeVisible()
})

test("a blocked stream shows the Danish screen-limit message on Afspilning", async ({ page }) => {
  await mockApi(page)
  const blocked = {
    ...live, id: "message|main|Liv|play/2", viewer: "Liv", profile: "main", kind: "message",
    title: "Der ses allerede på 2 skærme", season: undefined, episode: undefined, source: "Media Manager",
    quality: "", size_bytes: 0, position_bytes: 0, bytes_sent: 0, bits_per_second: 0, state: "playing",
    failure_code: "concurrent_stream_limit",
  }
  const terminated = { ...finished, id: "main||usenet/9", title: "Stoppet film", failure_code: "terminated_by_admin" }
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [blocked], history: [terminated] } } }))
  await page.goto("/afspilning")
  const card = page.getByRole("article", { name: "Liv ser Der ses allerede på 2 skærme" })
  await expect(card).toBeVisible()
  await expect(card.getByText("Der ses allerede på 2 skærme")).toBeVisible()
  await expect(card.getByText("Besked", { exact: true })).toBeVisible()
  await expect(card).toContainText("Grænsen for samtidige afspilninger blev nået.")
  const recent = page.getByRole("list", { name: "Seneste afspilninger" }).getByRole("listitem").filter({ hasText: "Stoppet film" })
  await expect(recent).toContainText("Afspilningen blev stoppet fra Afspilning.")
})

test("an owner confirms stopping only the selected playback session", async ({ page }) => {
  await mockApi(page)
  const stops: unknown[] = []
  await page.route("**/api/v1/system/playback**", async (route) => {
    if (route.request().method() === "POST") {
      expect(new URL(route.request().url()).pathname).toBe("/api/v1/system/playback/terminate")
      stops.push(route.request().postDataJSON())
      return route.fulfill({ json: { data: { terminated: true, cancelled_requests: 1 } } })
    }
    return route.fulfill({ json: { data: { live: stops.length ? [] : [live], history: [] } } })
  })
  await page.goto("/afspilning")
  const card = page.getByRole("article", { name: "Liv ser Phineas and Ferb" })
  const dialog = page.getByRole("dialog", { name: "Afslut stream?" })
  await card.getByRole("button", { name: "Afslut stream" }).click()
  await dialog.getByRole("button", { name: "Fortryd" }).click()
  expect(stops).toHaveLength(0)
  await card.getByRole("button", { name: "Afslut stream" }).click()
  await expect(dialog).toContainText("Liv")
  await dialog.getByRole("button", { name: "Afslut stream" }).click()
  await expect(card).toHaveCount(0)
  expect(stops).toEqual([{ session_id: live.id }])
})

test("a guest pass is created, shown with its end and can be extended", async ({ page }) => {
  const writes = await mockApi(page)
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, manifest_url: "https://stremio.example.test/t/manifest.json" } } }))
  const viewers: Array<Record<string, unknown>> = []
  await page.route("**/api/v1/settings/stremio/viewers**", async (route) => {
    const method = route.request().method()
    const body = JSON.parse(route.request().postData() ?? "{}")
    if (method === "POST") {
      writes.push({ method, path: "/api/v1/settings/stremio/viewers", body })
      viewers.push({ name: body.name, profile: body.profile, manifest_url: "https://stremio.example.test/g/manifest.json", created_at: "2026-12-14T10:00:00Z", expires_at: "2020-01-01T00:00:00Z" })
      return route.fulfill({ status: 201, json: { data: viewers[0] } })
    }
    if (method === "PATCH") {
      writes.push({ method, path: new URL(route.request().url()).pathname, body })
      viewers[0] = { ...viewers[0], expires_at: body.expires_in_hours ? "2099-01-01T12:00:00Z" : undefined }
      return route.fulfill({ json: { data: viewers[0] } })
    }
    return route.fulfill({ json: { data: viewers } })
  })
  await page.goto("/indstillinger/stremio")
  await page.locator("form").getByLabel("Navn").fill("Gæst")
  await page.locator("form").getByLabel("Adgang").selectOption("48")
  await page.getByRole("button", { name: "Tilføj person" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers", body: { name: "Gæst", profile: "main", expires_in_hours: 48 } })
  const row = page.getByRole("listitem").filter({ hasText: "Gæst" })
  await expect(row).toContainText("Gæstepas udløbet")
  await page.getByRole("button", { name: "Indstillinger for Gæst" }).click()
  await page.getByLabel("Forlæng Gæsts adgang").selectOption("168")
  await expect.poll(() => writes.at(-1)?.body).toEqual({ expires_in_hours: 168 })
  await expect(row).toContainText("Gæstepas til")
  await page.getByLabel("Forlæng Gæsts adgang").selectOption("0")
  await expect.poll(() => writes.at(-1)?.body).toEqual({ expires_in_hours: 0 })
  await expect(row).not.toContainText("Gæstepas")
})

test("Afspilning shows trends, sources, top titles and Stream Doctor findings", async ({ page }) => {
  await mockApi(page)
  const now = Date.now()
  const history = [
    { ...finished, id: "a", viewer: "Liv", title: "Frost", imdb: "tt1", source: "Bibliotek", started_at: new Date(now - 3_600_000).toISOString(), last_activity: new Date(now - 1_800_000).toISOString() },
    { ...finished, id: "b", viewer: "Far", title: "Frost", imdb: "tt1", source: "Usenet", ttfb_ms: 25_000, started_at: new Date(now - 86_400_000).toISOString(), last_activity: new Date(now - 82_800_000).toISOString() },
  ]
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [], history } } }))
  await page.goto("/afspilning")
  await expect(page.getByRole("img", { name: "Afspilninger pr. dag" })).toBeVisible()
  await page.getByRole("radio", { name: "Timer set" }).click()
  await expect(page.getByRole("img", { name: "Timer set pr. dag" })).toBeVisible()
  await expect(page.getByRole("heading", { name: "Kilder" })).toBeVisible()
  await expect(page.getByText("Mest sete")).toBeVisible()
  await expect(page.getByRole("listitem").filter({ hasText: "Frost" }).filter({ hasText: "2 personer" })).toBeVisible()
  await expect(page.getByText("Problem: Langsom start (25 s).")).toBeVisible()
})

test("the daily chart shows the day's value on hover, tap and keyboard", async ({ page }) => {
  await mockApi(page)
  const noon = (offset: number) => `${recentDay(offset)}T12:00:00Z`
  const at = (id: string, dayOffset: number, viewer: string) => {
    const started = noon(dayOffset)
    return { ...finished, id, viewer, title: "Frost", started_at: started, last_activity: new Date(Date.parse(started) + 1_800_000).toISOString() }
  }
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [], history: [
    at("today-a", 0, "Liv"), at("today-b", 0, "Far"), at("yesterday", -1, "Mor"),
  ] } } }))
  await page.goto("/afspilning")
  const chart = page.getByRole("img", { name: "Afspilninger pr. dag" })
  await expect(chart).toBeVisible()
  const tooltip = page.getByRole("status")
  await chart.focus()
  await page.keyboard.press("ArrowLeft")
  await expect(tooltip).toContainText("2 afspilninger")
  await page.keyboard.press("ArrowLeft")
  await expect(tooltip).toContainText("1 afspilning")
  await page.keyboard.press("Escape")
  await expect(tooltip).toHaveCount(0)
  const box = await chart.boundingBox()
  expect(box).not.toBeNull()
  await chart.click({ position: { x: box!.width - 4, y: box!.height / 2 } })
  await expect(tooltip).toContainText("2 afspilninger")
  await page.getByRole("radio", { name: "Timer set" }).click()
  await expect(tooltip).toHaveCount(0)
})

test("a person can get a new address, and a shared-looking address is flagged", async ({ page }) => {
  const writes = await mockApi(page)
  const viewer = { name: "Thor", profile: "main", manifest_url: "https://stremio.example.test/old/manifest.json", created_at: "2026-12-05T00:00:00Z" }
  await page.route("**/api/v1/settings/stremio", (route) => route.fulfill({ json: { data: { enabled: true, manifest_url: "https://stremio.example.test/t/manifest.json" } } }))
  await page.route("**/api/v1/settings/stremio/viewers**", async (route) => {
    if (route.request().method() === "POST") {
      writes.push({ method: "POST", path: new URL(route.request().url()).pathname, body: null })
      viewer.manifest_url = "https://stremio.example.test/new/manifest.json"
      return route.fulfill({ json: { data: viewer } })
    }
    return route.fulfill({ json: { data: [viewer] } })
  })
  const history = ["203.0.113.5", "198.51.100.7", "192.0.2.9", "100.64.1.1"].map((address, i) => ({ ...finished, id: `h${i}`, viewer: "Thor", address }))
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [], history } } }))
  await page.goto("/indstillinger/stremio")
  await expect(page.getByRole("listitem").filter({ hasText: "Thor" })).toContainText("Brugt fra 4 steder de sidste 7 dage")
  await page.getByRole("button", { name: "Indstillinger for Thor" }).click()
  await page.getByRole("button", { name: "Ny adresse til Thor" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Lav ny adresse" }).click()
  await expect.poll(() => writes.at(-1)?.path).toBe("/api/v1/settings/stremio/viewers/Thor/rotate")
  await page.getByRole("button", { name: "Vis Thors adresse" }).click()
  await expect(page.getByLabel("Thors personlige adresse")).toHaveValue("https://stremio.example.test/new/manifest.json")
})

test("Skærmtid shows each child's watch time per day", async ({ page }) => {
  await mockApi(page)
  const start = new Date()
  start.setHours(10, 0, 0, 0)
  const history = [
    { ...finished, id: "k1", viewer: "Liv", profile: "kids", started_at: start.toISOString(), last_activity: new Date(start.getTime() + 3_600_000).toISOString(), ended_at: undefined },
    { ...finished, id: "a1", viewer: "Far", profile: "main", started_at: start.toISOString(), last_activity: new Date(start.getTime() + 3_600_000).toISOString(), ended_at: undefined },
  ]
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [], history } } }))
  await page.goto("/afspilning")
  const table = page.getByRole("region", { name: "Skærmtid pr. barn" })
  await expect(table).toContainText("Liv")
  await expect(table).not.toContainText("Far")
  await expect(table.getByRole("row").filter({ hasText: "Liv" }).getByRole("cell").last()).toHaveText("1 t 0 min")
})

test("a sharing hint can make a new personal address in one click", async ({ page }) => {
  const writes = await mockApi(page)
  const alert = {
    viewer_id: "11111111-1111-4111-8111-111111111111", viewer: "Thor", profile: "main",
    addresses: ["198.51.100.7", "203.0.113.5"], titles: ["Frost"],
    first_seen: new Date().toISOString(), last_seen: new Date().toISOString(),
  }
  await page.route("**/api/v1/system/playback**", (route) => route.fulfill({ json: { data: { live: [], history: [], sharing_alerts: [alert] } } }))
  await page.goto("/afspilning")
  const notice = page.getByRole("list", { name: "Mulig deling" })
  await expect(notice).toContainText("Thor har afspillet fra to forskellige internetadresser på samme tid")
  await expect(notice).toContainText("Det gjaldt Frost")
  await notice.getByRole("button", { name: "Lav ny adresse" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/settings/stremio/viewers/Thor/rotate", body: null })
  const dialog = page.getByRole("dialog", { name: "Ny adresse til Thor" })
  await expect(dialog).toContainText("Den gamle adresse holder op med at virke med det samme")
  await expect(dialog.getByLabel("Ny personlig adresse")).toHaveValue("https://stremio.example.test/new/manifest.json")
})

test("Afspilning viser en venlig tom tilstand når ingen ser noget", async ({ page }) => {
  await mockApi(page)
  await mockPlayback(page, { live: [], history: [] })
  await page.goto("/afspilning")
  await expect(page.getByRole("heading", { level: 1, name: "Afspilning" })).toBeVisible()
  await expect(page.getByText("Ingen ser noget lige nu")).toBeVisible()
  await expect(page.getByText("Når nogen afspiller en film eller et afsnit i Stremio eller Nuvio, vises det her med det samme.")).toBeVisible()
  await expect(page.getByText("Ingen afspilninger endnu")).toBeVisible()
})

test("Afspilning viser flere aktive streams når skjoldet er aktivt", async ({ page }) => {
  await mockApi(page)
  const second = { ...live, id: "main|Mor|usenet/2", viewer: "Mor", profile: "main", kind: "movie", title: "Marty Supreme", year: 2025, season: undefined, episode: undefined, bits_per_second: 4_000_000, release: "Marty.Supreme.2025.1080p.WEB-DL" }
  const paused = { ...live, id: "kids|Far|usenet/3", viewer: "Far", title: "Frost", kind: "movie", season: undefined, episode: undefined, state: "paused", bits_per_second: 0, release: undefined }
  await mockPlayback(page, { live: [live, second, paused], history: [], shield: { enabled: true, active: true, live_streams: 3 } })
  await page.goto("/afspilning")
  await expect(page.getByRole("article", { name: "Liv ser Phineas and Ferb" })).toBeVisible()
  await expect(page.getByRole("article", { name: "Mor ser Marty Supreme" })).toBeVisible()
  await expect(page.getByRole("article", { name: "Far ser Frost" })).toBeVisible()
  await expect(page.getByText("2 spiller · 1 uden aktiv overførsel")).toBeVisible()
  await expect(page.getByRole("article", { name: "Far ser Frost" })).toContainText("Ingen overførsel")
  await expect(page.getByText("12 Mbit/s", { exact: true })).toBeVisible()
})

test("en fejlet afspilning vises i Stream Doctor", async ({ page }) => {
  await mockApi(page)
  const failed = {
    ...finished,
    id: "main|Far|usenet/failed",
    viewer: "Far",
    title: "Marty Supreme",
    failure_code: "source_unreachable",
    ttfb_ms: 25_000,
    started_at: new Date(Date.now() - 3_600_000).toISOString(),
    last_activity: new Date(Date.now() - 1_800_000).toISOString(),
    ended_at: new Date(Date.now() - 1_800_000).toISOString(),
  }
  await mockPlayback(page, { live: [], history: [failed] })
  await page.goto("/afspilning")
  await expect(page.getByRole("list", { name: "Seneste afspilninger" })).toContainText("Marty Supreme")
  await expect(page.getByText(/^Problem:/).first()).toBeVisible()
})

test("Afspilning viser en klar dansk fejl når API'et svarer 500", async ({ page }) => {
  const errors: string[] = []
  page.on("pageerror", (error) => errors.push(error.message))
  await mockApi(page)
  await mockPlayback(page, { status: 500 })
  await page.goto("/afspilning")
  await expect(page.getByRole("heading", { level: 1, name: "Afspilning" })).toBeVisible()
  await expect(page.getByText("Der skete en uventet fejl i Media Manager. Prøv igen.")).toBeVisible({ timeout: 15_000 })
  expect(errors).toEqual([])
})

test("Afspilning passer på en telefon uden vandret rulning", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  const longLive = { ...live, title: "Phineas and Ferb og den meget lange titel", release: "Phineas.and.Ferbs.Meget.Lange.Udgivelsesnavn.2007.DANiSH.1080p.WEB-DL" }
  const longHistory = { ...finished, title: "Marty Supreme med en meget lang titel", release: "Marty.Supreme.Meget.Lang.Udgivelse.2025.DANiSH.1080p.WEB-DL" }
  await mockPlayback(page, { live: [longLive], history: [longHistory], shield: { enabled: true, active: true, live_streams: 1 } })
  await page.goto("/afspilning")
  await expect(page.getByRole("article", { name: `Liv ser ${longLive.title}` })).toBeVisible()
  await expect(page.getByRole("heading", { name: "Seneste afspilninger" })).toBeVisible()
  await page.waitForLoadState("networkidle")
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, "no horizontal page scrolling").toBeLessThanOrEqual(1)
})
