import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Samlinger uploads a tile picture, sets a backdrop and removes own art", async ({ page }) => {
  const writes = await mockApi(page)
  const tile = { id: "mm-film", title: "Film", emoji: "🎬", own_cover: false, own_logo: false, rows: 4, hero: "" }
  await page.route("**/api/v1/system/nuvio-collections/**", async (route) => {
    const method = route.request().method()
    const path = new URL(route.request().url()).pathname
    if (method === "GET") return route.fulfill({ json: { data: [{ id: "c", title: "Biblioteker", folders: [tile] }] } })
    writes.push({ method, path, body: route.request().headers()["content-type"] })
    if (path.endsWith("/cover")) tile.own_cover = method === "PUT"
    return route.fulfill({ status: 204 })
  })
  await page.goto("/kataloger/samlinger")
  await expect(page.getByText("Film · 4 rækker")).toBeVisible()
  await page.getByLabel("Nyt billede til Film").setInputFiles({ name: "film.jpg", mimeType: "image/jpeg", buffer: Buffer.from([0xff, 0xd8, 0xff]) })
  await expect.poll(() => writes.at(-1)).toEqual({ method: "PUT", path: "/api/v1/system/nuvio-collections/main/tiles/mm-film/cover", body: "image/jpeg" })
  await expect(page.getByText("Film · 4 rækker · eget billede")).toBeVisible()
  await page.getByLabel("Baggrund bag Film").fill("https://image.tmdb.org/t/p/original/x.jpg")
  await page.getByRole("button", { name: "Gem" }).click()
  await expect.poll(() => writes.at(-1)?.path).toBe("/api/v1/system/nuvio-collections/main/tiles/mm-film/hero")
  await page.getByRole("button", { name: "Fjern eget billede fra Film" }).click()
  await expect.poll(() => writes.at(-1)?.method).toBe("DELETE")
})
