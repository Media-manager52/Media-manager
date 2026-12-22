import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("System → Opgaver names the background work in Danish", async ({ page }) => {
  await mockApi(page)
  await page.goto("/system/opgaver")
  await expect(page.getByRole("cell", { name: /Scan Plex/ })).toBeVisible()
  await expect(page.getByText("2 · 1 forfaldne")).toBeVisible()
})

test("Filer lists managed files and what is still missing", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/files**", (route) => route.fulfill({ json: { data: [{ id: "f", media_id: "m", media_kind: "movie", title: "Frost", year: 2013, root_name: "Film", destination_relative: "Frost (2013)/Frost.mkv", source_relative: "", plex_visible_target: "", state: "current", generation: 1, plex_confirmed: true, variant: "default", origin: "adoption", quality_profile: "", quality_evidence_state: "unassessed", quality_evidence: {} }] } }))
  await page.route("**/api/v1/wanted**", (route) => route.fulfill({ json: { data: [{ workflow_id: "w", media_id: "m2", media_kind: "series", title: "Klassen", year: 2016, variant: "season:10", gap: "missing", current_state: "needs_attention", owner_action_required: true, attention_detail: "Plex nåede det ikke", updated_at: new Date().toISOString() }] } }))
  await page.goto("/bibliotek/filer")
  const files = page.getByRole("list", { name: "Filer" })
  await expect(files).toContainText("Frost (2013)")
  await expect(files).toContainText("Overtaget")
  await expect(files).toContainText("I Plex")
  await page.getByRole("radio", { name: "Mangler stadig" }).click()
  await expect(page.getByRole("list", { name: "Mangler" })).toContainText("Kræver dig")
})

test("Titelsamlinger creates a collection from library search and deletes one", async ({ page }) => {
  const writes = await mockApi(page)
  const collections: Array<Record<string, unknown>> = []
  await page.route("**/api/v1/collections**", async (route) => {
    const method = route.request().method()
    if (method === "POST") {
      const body = route.request().postDataJSON()
      writes.push({ method, path: "/api/v1/collections", body })
      collections.push({ id: "c1", name: body.name, description: body.description, created_at: new Date().toISOString(), updated_at: new Date().toISOString(), members: [{ id: "m1", kind: "movie", title: "Frost", year: 2013, identities: [] }] })
      return route.fulfill({ status: 201, json: { data: collections[0] } })
    }
    if (method === "DELETE") {
      writes.push({ method, path: new URL(route.request().url()).pathname, body: null })
      collections.length = 0
      return route.fulfill({ status: 204 })
    }
    return route.fulfill({ json: { data: collections } })
  })
  await page.route("**/api/v1/media?q=**", (route) => route.fulfill({ json: { data: [{ id: "m1", kind: "movie", title: "Frost", year: 2013, identities: [] }] } }))
  await page.goto("/bibliotek/samlinger")
  await page.getByLabel("Navn", { exact: true }).fill("Disney")
  await page.getByRole("searchbox", { name: "Find titler til samlingen" }).fill("fro")
  await page.getByRole("button", { name: "Tilføj Frost" }).click()
  await page.getByRole("button", { name: "Opret samling" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/collections", body: { name: "Disney", description: "", media_ids: ["m1"] } })
  await expect(page.getByRole("heading", { name: "Disney" })).toBeVisible()
  await page.getByRole("button", { name: "Slet samlingen Disney" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Slet samling" }).click()
  await expect.poll(() => writes.at(-1)?.method).toBe("DELETE")
})

test("Lister creates an IMDb list and uploads its CSV", async ({ page }) => {
  const writes = await mockApi(page)
  const lists: Array<Record<string, unknown>> = []
  await page.route("**/api/v1/import-lists**", async (route) => {
    const method = route.request().method()
    const path = new URL(route.request().url()).pathname
    if (method === "POST" && path.endsWith("/snapshots")) {
      writes.push({ method, path, body: route.request().headers()["content-type"] })
      return route.fulfill({ status: 201, json: { data: { id: "s", import_list_id: "l1", source_digest: "x", item_count: 12, pending_count: 5, existing_count: 7, unsupported_count: 0, created_at: new Date().toISOString() } } })
    }
    if (method === "POST") {
      const body = route.request().postDataJSON()
      writes.push({ method, path, body })
      lists.push({ id: "l1", name: body.name, provider: "imdb_export", enabled: true, created_at: "", updated_at: "" })
      return route.fulfill({ status: 201, json: { data: lists[0] } })
    }
    return route.fulfill({ json: { data: lists } })
  })
  await page.goto("/lister")
  await page.getByLabel("Ny IMDb-liste").fill("Min watchlist")
  await page.getByRole("button", { name: "Opret", exact: true }).click()
  await expect.poll(() => writes.at(-1)?.body).toEqual({ name: "Min watchlist", provider: "imdb_export", enabled: true })
  await page.getByLabel("Upload CSV til Min watchlist").setInputFiles({ name: "list.csv", mimeType: "text/csv", buffer: Buffer.from("Const,Title\ntt1,Frost\n") })
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/import-lists/l1/snapshots", body: "text/csv" })
  await expect(page.getByText(/12 titler læst, 5 nye/)).toBeVisible()
})

test("Kilder reads a Prowlarr backup and adds chosen indexers turned off", async ({ page }) => {
  const writes = await mockApi(page)
  const review = { id: "p1", state: "reviewed", parser_version: "1", created_at: new Date().toISOString(), candidates: [{ id: "c1", import_id: "p1", name: "NZBgeek", implementation: "Newznab", base_url: "https://api.nzbgeek.info", categories: [2000], sanitized_config: {}, secret_ref: "NEWZNAB_NZBGEEK_API_KEY", review_state: "ready" }] }
  await page.route("**/api/v1/imports/prowlarr**", async (route) => {
    const path = new URL(route.request().url()).pathname
    writes.push({ method: "POST", path, body: path.endsWith("/approve") ? route.request().postDataJSON() : route.request().headers()["content-type"] })
    return route.fulfill({ json: { data: path.endsWith("/approve") ? { ...review, candidates: [{ ...review.candidates[0], created_instance_id: "i1" }] } : review } })
  })
  await page.goto("/kilder")
  await page.getByLabel("Prowlarr-backup").setInputFiles({ name: "backup.zip", mimeType: "application/zip", buffer: Buffer.from("PK") })
  const list = page.getByRole("list", { name: "Indexere i backuppen" })
  await list.getByLabel("NZBgeek").check()
  await expect(list.getByRole("textbox")).toHaveValue("NEWZNAB_NZBGEEK_API_KEY")
  await page.getByRole("button", { name: "Tilføj valgte (slået fra)" }).click()
  await expect.poll(() => writes.at(-1)).toEqual({ method: "POST", path: "/api/v1/imports/prowlarr/p1/approve", body: { candidates: [{ id: "c1", secret_ref: "NEWZNAB_NZBGEEK_API_KEY" }] } })
  await expect(list).toContainText("Tilføjet")
})

test("a title without files can be archived, and the archive undone", async ({ page }) => {
  await page.clock.install()
  const writes = await mockApi(page)
  const id = "0190a1b2-0000-7000-8000-0000000000aa"
  let archived = false
  await page.route(`**/api/v1/media/${id}/detail`, (route) => archived
    ? route.fulfill({ status: 404, json: { error: { code: "not_found", message: "media not found" } } })
    : route.fulfill({ json: { data: { media: { id, kind: "movie", title: "Glemt film", year: 2001, identities: [] }, workflows: [], seasons: [], files: [] } } }))
  await page.route(`**/api/v1/media/${id}/*archive`, (route) => {
    const path = new URL(route.request().url()).pathname
    archived = path.endsWith("/archive")
    writes.push({ method: "POST", path, body: null })
    return route.fulfill({ status: 202, json: { data: {} } })
  })
  await page.goto(`/bibliotek/${id}`)
  await page.getByRole("button", { name: "Arkivér" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Arkivér" }).click()
  await expect(page.getByRole("dialog")).toContainText("er arkiveret")
  // The page reads its title again every minute, and the server no longer has it.
  const later = page.waitForResponse("**/api/v1/settings/modules")
  await page.clock.fastForward(65_000)
  await page.evaluate(() => window.dispatchEvent(new Event("visibilitychange")))
  await later
  await page.waitForLoadState("networkidle")
  await page.getByRole("dialog").getByRole("button", { name: "Fortryd" }).click()
  await expect.poll(() => writes.map((w) => w.path)).toEqual([`/api/v1/media/${id}/archive`, `/api/v1/media/${id}/unarchive`])
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(page.getByRole("heading", { level: 1, name: "Glemt film" })).toBeVisible()
})

const ownFile = (id: string, episode: number, purgeAfter: number) => ({
  id, cycle_id: "c1", media_id: "m", media_title: "Gammel serie", adopted_file_id: `a-${id}`, root_id: "root", entry_kind: "real_file", purpose: "upgrade_displacement",
  original_relative: `Gammel serie (1999)/afsnit ${episode}.mkv`, recycle_relative: "x", altmount_source_retained: false, purge_after: new Date(Date.now() + purgeAfter).toISOString(),
  state: "retained", confirmation_required: true, restore_attempts: 0, created_at: new Date(Date.now() - 86_400_000).toISOString(),
})

test("the owner's own replaced files are put back together, or deleted only after ticking the warning", async ({ page }) => {
  const writes = await mockApi(page)
  const entries = [ownFile("r1", 1, -3_600_000), ownFile("r2", 2, -3_600_000)]
  await page.route("**/api/v1/recycle**", async (route) => {
    if (route.request().method() === "POST") {
      writes.push({ method: "POST", path: new URL(route.request().url()).pathname, body: route.request().postDataJSON() })
      return route.fulfill({ status: 202, json: { data: { status: "ok", id: "r1" } } })
    }
    return route.fulfill({ json: { data: entries } })
  })
  await page.goto("/system/papirkurv")
  await expect(page.getByText("2 egne filer")).toBeVisible()
  await page.getByRole("button", { name: "Slet for altid" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("Gammel serie (1999)/afsnit 1.mkv")
  await expect(dialog).toContainText("Gammel serie (1999)/afsnit 2.mkv")
  await expect(dialog.getByRole("button", { name: "Slet for altid" })).toBeDisabled()
  await dialog.getByLabel(/Jeg forstår/).check()
  await dialog.getByRole("button", { name: "Slet for altid" }).click()
  // Every file is deleted by itself.
  await expect.poll(() => writes.map((write) => write.path)).toEqual(["/api/v1/recycle/r1/confirm-purge", "/api/v1/recycle/r2/confirm-purge"])
  expect(writes.map((write) => write.body)).toEqual([{ confirmation: "PURGE RETAINED ADOPTED FILE" }, { confirmation: "PURGE RETAINED ADOPTED FILE" }])
  await expect(dialog).toHaveCount(0)
  // One restore covers all of them.
  await page.getByRole("button", { name: "Læg tilbage" }).click()
  await dialog.getByRole("button", { name: "Læg tilbage" }).click()
  await expect.poll(() => writes.slice(2)).toEqual([{ method: "POST", path: "/api/v1/recycle/r1/restore-adopted", body: { confirmation: "RESTORE RETAINED ADOPTED FILE AFTER PLEX VERIFICATION" } }])
})

test("the owner's own files cannot be deleted before the server allows it", async ({ page }) => {
  await mockApi(page)
  await page.route("**/api/v1/recycle", (route) => route.fulfill({ json: { data: [ownFile("r1", 1, 86_400_000)] } }))
  await page.goto("/system/papirkurv")
  await expect(page.getByText(/1 egen fil · kan slettes fra/)).toBeVisible()
  await expect(page.getByRole("button", { name: "Læg tilbage" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Slet for altid" })).toHaveCount(0)
})

test("deleting the owner's own files goes on where it stopped", async ({ page }) => {
  await mockApi(page)
  const entries = [ownFile("r1", 1, -3_600_000), ownFile("r2", 2, -3_600_000), ownFile("r3", 3, -3_600_000)]
  const asked: string[] = []
  await page.route("**/api/v1/recycle**", async (route) => {
    if (route.request().method() !== "POST") return route.fulfill({ json: { data: entries } })
    const id = new URL(route.request().url()).pathname.split("/").at(-2)!
    asked.push(id)
    if (id === "r2" && asked.length === 2) return route.fulfill({ status: 503, json: { error: { code: "service_unavailable", message: "database is busy" } } })
    // Like the server: a file it has agreed to delete is not one that can be asked for.
    if (asked.filter((other) => other === id).length > 1 && id !== "r2") return route.fulfill({ status: 409, json: { error: { code: "purge_not_confirmed", message: "not a candidate" } } })
    return route.fulfill({ status: 202, json: { data: { status: "ok", id } } })
  })
  await page.goto("/system/papirkurv")
  await page.getByRole("button", { name: "Slet for altid: Gammel serie" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByLabel(/Jeg forstår/).check()
  await dialog.getByRole("button", { name: "Slet for altid" }).click()
  await expect(dialog.getByRole("listitem").first()).toContainText("afsnit 1.mkv · slettes")
  await expect(dialog.getByRole("listitem").nth(1)).not.toContainText("slettes")
  await dialog.getByRole("button", { name: "Slet for altid" }).click()
  await expect(dialog).toHaveCount(0)
  expect(asked).toEqual(["r1", "r2", "r2", "r3"])
})
