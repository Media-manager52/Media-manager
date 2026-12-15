import { expect, test, type Page } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

const pixel = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="
const now = "2026-11-03T12:00:00Z"

test.beforeEach(async ({ page }) => {
  await page.route("**/*", (route) => new URL(route.request().url()).hostname === "127.0.0.1" ? route.fallback() : route.abort())
})

/** The search field: in the menu on a computer, behind the header button on a phone. */
async function openSearch(page: Page) {
  if (test.info().project.name === "mobile") await page.getByRole("button", { name: "Søg i dine titler" }).click()
  return page.getByRole("searchbox", { name: "Søg i dine titler" })
}

test("the overview shows what was most recently added", async ({ page }) => {
  await mockApi(page)
  await page.goto("/")
  const link = page.getByRole("list", { name: "Senest tilføjet" }).getByRole("link", { name: /Testserien/ })
  await expect(link).toContainText("S01E02")
  await link.click()
  await expect(page).toHaveURL(new RegExp(`/bibliotek/${ids.series}$`))
})

test("the overview says so when nothing has been added yet", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/media/recent*", (route) => route.fulfill({ json: { data: [] } }))
  await page.goto("/")
  await expect(page.getByText("Intet er hentet endnu")).toBeVisible()
})

test("the search field finds a title from any page", async ({ page }) => {
  await mockApi(page)
  const mediaQueries: string[] = []
  page.on("request", (req) => {
    const url = new URL(req.url())
    if (url.pathname === "/api/v1/media") mediaQueries.push(url.search)
  })
  await page.goto("/kilder")
  const field = await openSearch(page)
  await field.fill("testf")
  const results = page.getByRole("list", { name: "Fundne titler" })
  await expect(results.getByRole("link")).toHaveCount(1)
  expect(mediaQueries.some((q) => q.includes("q=testf"))).toBe(true)
  expect(mediaQueries.some((q) => q.includes("offset="))).toBe(false)
  await results.getByRole("link", { name: /Testfilmen/ }).click()
  await expect(page).toHaveURL(new RegExp(`/bibliotek/${ids.movie}$`))
  await expect(page.getByRole("list", { name: "Fundne titler" })).toBeHidden()
})

test("Enter in the search field opens the library with that search", async ({ page }) => {
  await mockApi(page)
  await page.goto("/bibliotek?q=intet")
  await expect(page.getByRole("searchbox", { name: "Søg i biblioteket" })).toHaveValue("intet")
  const field = await openSearch(page)
  await field.fill("serien")
  await field.press("Enter")
  await expect(page).toHaveURL(/\/bibliotek\?q=serien$/)
  await expect(page.getByRole("searchbox", { name: "Søg i biblioteket" })).toHaveValue("serien")
  await expect(page.getByRole("link", { name: /Testserien/ })).toBeVisible()
  await expect(page.getByRole("link", { name: /Testfilmen/ })).toHaveCount(0)
})

test("a search with no match offers to add it as a new title", async ({ page }) => {
  await mockApi(page)
  await page.goto("/")
  const field = await openSearch(page)
  await field.fill("Nyfilmen")
  await expect(page.getByText("Ingen af dine titler passer.")).toBeVisible()
  await page.getByRole("link", { name: 'Find "Nyfilmen" som ny titel' }).click()
  await expect(page).toHaveURL(/\/tilfoej\?q=Nyfilmen$/)
  await expect(page.getByText("Nyfilmen").last()).toBeVisible()
  await expect(page.getByRole("button", { name: /Nyfilmen/ }).or(page.getByRole("link", { name: /Nyfilmen/ })).first()).toBeVisible()
})

test("the library sorts by newest file and filters by folder", async ({ page }) => {
  await mockApi(page)
  await page.goto("/bibliotek")
  const titles = page.locator(`main a[href^="/bibliotek/"]:not([href="/bibliotek/mangler"])`)
  await expect(titles).toHaveCount(2)
  await expect(titles.first()).toContainText("Testfilmen")
  await page.getByLabel("Sortér").selectOption("senest-tilfoejet")
  await expect(page).toHaveURL(/sort=senest-tilfoejet/)
  await expect(titles.first()).toContainText("Testserien")
  await expect(page.getByLabel("Mappe").locator("option")).toHaveText(["Alle mapper", "Film (1)"])
  await page.getByLabel("Mappe").selectOption({ label: "Film (1)" })
  await expect(page).toHaveURL(new RegExp(`mappe=${ids.root}`))
  await expect(titles).toHaveCount(1)
  await expect(titles.first()).toContainText("Testfilmen")
})

test("a folder filter never shows titles when the status is unknown", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/library*", (route) => route.fulfill({ status: 500, json: { error: { code: "internal", message: "down" } } }))
  await page.goto(`/bibliotek?mappe=${ids.root}`)
  await expect(page.getByText("kræver titlernes status")).toBeVisible()
  await expect(page.locator(`main a[href^="/bibliotek/"]:not([href="/bibliotek/mangler"])`)).toHaveCount(0)
})

test("the library asks the server for one page and a search at a time", async ({ page }) => {
  await mockApi(page)
  const libraryQueries: URLSearchParams[] = []
  const catalogPages: string[] = []
  page.on("request", (request) => {
    const url = new URL(request.url())
    if (url.pathname === "/api/v1/media" && url.searchParams.get("limit") === "200") catalogPages.push(url.search)
  })
  await page.route("**/api/v1/library*", (route) => {
    const params = new URL(route.request().url()).searchParams
    libraryQueries.push(params)
    const entity = (index: number) => ({ id: `00000000-0000-4000-8000-${String(index).padStart(12, "0")}`, kind: "movie", title: `Testfilm ${index}`, year: 2024, identities: [], status: { media_id: `00000000-0000-4000-8000-${String(index).padStart(12, "0")}`, in_plex: true, missing: 0, attention: false, root_ids: [] } })
    const q = params.get("q")
    const items = q === "særlig" ? [{ ...entity(999), title: "Særlig film" }] : params.get("offset") === "120" ? [entity(121)] : Array.from({ length: 120 }, (_, index) => entity(index + 1))
    const total = q === "særlig" ? 1 : 121
    return route.fulfill({ json: { data: { items, total, limit: 120, offset: Number(params.get("offset") ?? 0), unknown: 0, folders: [], kind_counts: { all: total, movies: total, series: 0 }, status_counts: { all: total, missing: 0, attention: 0, not_fetched: 0 } } } })
  })
  await page.goto("/bibliotek")
  await expect(page.getByRole("link", { name: /Testfilm 1\b/ })).toBeVisible()
  expect(catalogPages).toEqual([])
  expect(libraryQueries[0].get("limit")).toBe("120")
  expect(libraryQueries[0].get("sort")).toBe("title")
  expect(libraryQueries[0].get("offset")).toBeNull()
  await page.getByRole("button", { name: /Vis flere \(1 tilbage\)/ }).click()
  await expect(page.getByRole("link", { name: /Testfilm 121\b/ })).toBeVisible()
  expect(libraryQueries.at(-1)?.get("offset")).toBe("120")
  await page.getByRole("searchbox", { name: "Søg i biblioteket" }).fill("særlig")
  await expect(page.getByRole("link", { name: /Særlig film/ })).toBeVisible()
  expect(libraryQueries.at(-1)?.get("q")).toBe("særlig")
  expect(libraryQueries.at(-1)?.get("offset")).toBeNull()
  await page.getByRole("radiogroup", { name: "Status" }).getByRole("radio", { name: /Kræver handling/ }).click()
  await expect.poll(() => libraryQueries.at(-1)?.get("status")).toBe("attention")
})

test("a failed library refresh keeps the loaded titles visible", async ({ page }) => {
  await mockApi(page)
  let fail = false
  let calls = 0
  await page.route("**/api/v1/library*", (route) => {
    calls++
    if (fail) return route.fulfill({ status: 503, json: { error: { code: "database_error", message: "offline" } } })
    return route.fulfill({ json: { data: {
      items: [{ id: ids.movie, kind: "movie", title: "Testfilmen", year: 2024, identities: [], status: { media_id: ids.movie, in_plex: true, missing: 0, attention: false } }],
      total: 2, limit: 120, offset: 0, unknown: 0, folders: [],
      kind_counts: { all: 2, movies: 1, series: 1 }, status_counts: { all: 2, missing: 0, attention: 0, not_fetched: 0 },
    } } })
  })
  await page.goto("/bibliotek")
  await expect(page.getByRole("link", { name: /Testfilmen/ })).toBeVisible()
  await expect(page.getByText(/^Status kontrolleret /)).toBeVisible()
  fail = true
  const before = calls
  await page.getByRole("button", { name: "Kontrollér igen" }).click()
  await expect.poll(() => calls).toBeGreaterThan(before)
  await expect(page.getByRole("alert")).toContainText("Kunne ikke hente data")
  await expect(page.getByText(/De titler, der allerede er hentet, bliver vist/)).toBeVisible()
  await expect(page.getByRole("link", { name: /Testfilmen/ })).toBeVisible()
  await expect(page.getByRole("button", { name: /Vis flere \(1 tilbage\)/ })).toBeVisible()
  await expect(page.getByText(/^Status kontrolleret /)).toBeVisible()
})

test("a failed next page keeps the loaded titles and can try that page again", async ({ page }) => {
  await mockApi(page)
  let failNext = true
  await page.route("**/api/v1/library*", (route) => {
    const params = new URL(route.request().url()).searchParams
    const offset = params.get("offset") ?? "0"
    if (offset === "1" && failNext) return route.fulfill({ status: 503, json: { error: { code: "database_error", message: "offline" } } })
    const item = offset === "1"
      ? { id: ids.series, kind: "series", title: "Testserien", year: 2020, identities: [], status: { media_id: ids.series, in_plex: true, missing: 0, attention: false } }
      : { id: ids.movie, kind: "movie", title: "Testfilmen", year: 2024, identities: [], status: { media_id: ids.movie, in_plex: true, missing: 0, attention: false } }
    return route.fulfill({ json: { data: {
      items: [item], total: 2, limit: 120, offset: Number(offset), unknown: 0, folders: [],
      kind_counts: { all: 2, movies: 1, series: 1 }, status_counts: { all: 2, missing: 0, attention: 0, not_fetched: 0 },
    } } })
  })
  await page.goto("/bibliotek")
  await expect(page.getByRole("link", { name: /Testfilmen/ })).toBeVisible()
  await page.getByRole("button", { name: /Vis flere \(1 tilbage\)/ }).click()
  await expect(page.getByRole("alert")).toContainText("Kunne ikke hente data")
  await expect(page.getByRole("link", { name: /Testfilmen/ })).toBeVisible()
  await expect(page.getByRole("link", { name: /Testserien/ })).toHaveCount(0)
  await expect(page.getByRole("button", { name: /Vis flere \(1 tilbage\)/ })).toBeVisible()
  failNext = false
  await page.getByRole("button", { name: "Prøv igen" }).click()
  await expect(page.getByRole("link", { name: /Testserien/ })).toBeVisible()
  await expect(page.getByRole("alert")).toHaveCount(0)
})

test("a long pasted library search is clamped instead of failing", async ({ page }) => {
  await mockApi(page)
  const queries: string[] = []
  await page.route("**/api/v1/library*", (route) => {
    const q = new URL(route.request().url()).searchParams.get("q") ?? ""
    queries.push(q)
    if (q.length > 200) return route.fulfill({ status: 400, json: { error: { code: "invalid_query", message: "the search text is too long" } } })
    return route.fulfill({ json: { data: {
      items: [{ id: ids.movie, kind: "movie", title: "Testfilmen", year: 2024, identities: [], status: { media_id: ids.movie, in_plex: true, missing: 0, attention: false } }],
      total: 1, limit: 120, offset: 0, unknown: 0, folders: [],
      kind_counts: { all: 2, movies: 1, series: 1 }, status_counts: { all: 2, missing: 0, attention: 0, not_fetched: 0 },
    } } })
  })
  const long = "x".repeat(250)
  await page.goto(`/bibliotek?q=${long}`)
  await expect(page.getByRole("link", { name: /Testfilmen/ })).toBeVisible()
  await expect(page.getByRole("alert")).toHaveCount(0)
  expect(queries.every((query) => query.length <= 200)).toBe(true)
  expect(queries.some((query) => query.length === 200)).toBe(true)
  await expect(page.getByRole("searchbox", { name: "Søg i biblioteket" })).toHaveValue(long.slice(0, 200))
})

const second = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
const third = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
function waitingCase(id: string, title: string, extra: unknown[] = []) {
  return {
    id, media_id: ids.movie, media_kind: "movie", title, year: 2024, variant: "default", state: "needs_attention", revision: 2,
    attention_code: "acquisition_attempts_exhausted", attention_detail: "All attempts were used.", owner_action_required: true,
    adopted_replacement_confirmation_required: false, created_at: now, updated_at: now,
    available_actions: [
      { action: "open_round_from_known", operation_id: "openRoundFromKnown", method: "POST", path: `/api/v1/workflows/${id}/rounds/from-known`, effect: "provider", available: true },
      { action: "cancel", operation_id: "cancelWorkflow", method: "POST", path: `/api/v1/workflows/${id}/cancel`, effect: "write", available: true },
      ...extra,
    ],
  }
}

test("one button handles a whole group and reports each case honestly", async ({ page }) => {
  const writes = await mockApi(page)
  const cases = [waitingCase(ids.attention, "Første film"), waitingCase(second, "Anden film"), waitingCase(third, "Tredje film")]
  await page.route("**/api/v1/workflows?*", (route) => route.fulfill({ json: { data: new URL(route.request().url()).searchParams.get("offset") && new URL(route.request().url()).searchParams.get("offset") !== "0" ? [] : cases } }))
  await page.route(`**/api/v1/workflows/${second}/rounds/from-known`, (route) => route.fulfill({ status: 409, json: { error: { code: "conflict", message: "no known release is eligible" } } }))
  await page.goto("/handling")
  await expect(page.getByRole("button", { name: /Annullér for/ })).toHaveCount(0)
  await page.getByRole("button", { name: "Prøv kendte udgivelser for alle 3" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("3 sager, én ad gangen")
  await expect(dialog).toContainText("tæller med i dagens grænser")
  expect(writes).toEqual([])
  await dialog.getByRole("button", { name: "Prøv kendte udgivelser for 3" }).click()
  await expect(dialog.getByRole("status")).toContainText("sat i gang for 2 af 3 sager")
  await expect(dialog).toContainText("1 kunne ikke startes")
  await expect(dialog).toContainText("Anden film:")
  expect(writes.map((write) => write.path)).toEqual([`/api/v1/workflows/${ids.attention}/rounds/from-known`, `/api/v1/workflows/${third}/rounds/from-known`])
  await dialog.getByRole("button", { name: "Luk" }).last().click()
  await expect(dialog).toBeHidden()
})

test("a single case gets no group button, and a group can be abandoned", async ({ page }) => {
  const writes = await mockApi(page)
  await page.goto("/handling")
  await expect(page.getByRole("button", { name: /for alle/ })).toHaveCount(0)
  const cases = [waitingCase(ids.attention, "Første film"), waitingCase(second, "Anden film")]
  await page.route("**/api/v1/workflows?*", (route) => route.fulfill({ json: { data: cases } }))
  await page.reload()
  await page.getByRole("button", { name: "Prøv kendte udgivelser for alle 2" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Fortryd" }).click()
  await expect(page.getByRole("dialog")).toBeHidden()
  expect(writes).toEqual([])
})

test("lists show what a followed MDBList list added and follow a new list by its address", async ({ page }) => {
  const writes = await mockApi(page)
  await page.goto("/lister")
  await expect(page.getByText("3 titler på listen: 1 tilføjet · 1 fandtes allerede · 1 prøves igen.")).toBeVisible()
  await expect(page.getByText("Serier: Serier · standardprofilen")).toBeVisible()
  await page.getByRole("button", { name: "Vis titler" }).click()
  await expect(page.getByText("TMDB har ingen afsnit for serien endnu.")).toBeVisible()
  await expect(page.getByRole("link", { name: "Testserien" })).toHaveAttribute("href", `/bibliotek/${ids.series}`)
  await page.getByRole("button", { name: "Læs nu" }).click()
  await expect.poll(() => writes.map((write) => `${write.method} ${write.path}`)).toContain("POST /api/v1/import-lists/44444444-4444-4444-8444-444444444444/sync")
  await page.getByRole("button", { name: "Tilføj liste" }).click()
  await page.getByLabel("Listens adresse").fill("https://mdblist.com/lists/someone/julefilm")
  await page.getByRole("button", { name: "Følg liste" }).click()
  await expect.poll(() => writes.find((write) => write.method === "POST" && write.path === "/api/v1/import-lists")?.body).toEqual({
    name: "", enabled: true, movie_root_id: "", movie_quality_profile_id: "", series_root_id: "", series_quality_profile_id: "",
    url: "https://mdblist.com/lists/someone/julefilm", provider: "mdblist",
  })
})

test("sources show how many downloads from each indexer were approved", async ({ page }) => {
  await mockApi(page)
  await page.goto("/kilder")
  await expect(page.getByText("6 af 8 (75 %)")).toBeVisible()
  await expect(page.getByRole("progressbar", { name: "Godkendte downloads de seneste 30 dage" })).toBeVisible()
})

test("sources show the newest-uploads reader and let the owner set the page size", async ({ page }) => {
  await mockApi(page)
  const patches: unknown[] = []
  await page.route("**/api/v1/settings/integrations/*", (route) => {
    if (route.request().method() !== "PATCH") return route.fallback()
    patches.push(route.request().postDataJSON())
    return route.fulfill({ json: {} })
  })
  await page.goto("/kilder")
  await page.getByText("Flere detaljer").click()
  await expect(page.getByText(/Nye uploads læst .+ · 3 passede til ventende titler sidste døgn/)).toBeVisible()
  await page.getByRole("button", { name: "Rediger" }).first().click()
  const pageSize = page.getByLabel("Resultater pr. svar (højst 500)")
  await expect(pageSize).toHaveValue("100")
  await pageSize.fill("501")
  await expect(page.getByRole("alert")).toContainText("højst 500")
  await pageSize.fill("300")
  await page.getByRole("dialog").getByRole("button", { name: "Gem" }).click()
  await expect.poll(() => patches).toEqual([{ page_limit: 300 }])
})

test("the calendar shows a poster, marks episodes that have not been sent and groups a show's day", async ({ page }) => {
  await mockApi(page)
  const day = (offset: number) => {
    const date = new Date(Date.now() + offset * 86_400_000)
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`
  }
  const entry = { media_id: ids.series, media_kind: "series", media_title: "Testserien", workflow_id: ids.season, variant: "season:2:episode:1", season: 2, monitored: true }
  await page.route("**/api/v1/calendar*", (route) => route.fulfill({ json: { data: [
    { ...entry, episode: 1, episode_title: "Sendt", air_date: day(-1), workflow_state: "waiting" },
    { ...entry, episode: 2, episode_title: "Senere", air_date: day(3), workflow_state: "waiting", poster_url: pixel },
    { ...entry, episode: 3, episode_title: "Tidligt ude", air_date: day(3), workflow_state: "plex_confirmed" },
  ] } }))
  await page.goto("/kalender")
  const row = (name: string) => page.getByRole("link", { name: new RegExp(name) })
  await expect(row("Sendt")).toContainText("Venter")
  // Two episodes of the same show and day are one picture that counts both states.
  const later = row("S02E02–E03 · 2 afsnit")
  await expect(later).toContainText("1 Kommer")
  await expect(later).toContainText("1 I Plex")
  await expect(later.locator("img")).toHaveAttribute("src", pixel)
  await expect(page.getByText("2 afsnit", { exact: true })).toBeVisible()
})
