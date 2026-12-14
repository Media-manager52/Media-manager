import { expect, test } from "@playwright/test"

import { mockApi } from "./mock-api"

test("Nuvio-profiler checks first and updates every profile after confirming", async ({ page }) => {
  const writes = await mockApi(page)
  let status: Record<string, unknown> = { available: true, last: { mode: "check", finished_at: new Date().toISOString(), ok: true, summary: "skal opdateres: 11, problemer: 2", output: ["Daddy (voksen): skal opdateres"] } }
  await page.route("**/api/v1/system/nuvio-profiles", async (route) => {
    if (route.request().method() === "POST") {
      const body = route.request().postDataJSON()
      writes.push({ method: "POST", path: "/api/v1/system/nuvio-profiles", body })
      status = { ...status, pending: { mode: body.mode, requested_at: new Date().toISOString() } }
      return route.fulfill({ status: 202, json: { data: body } })
    }
    return route.fulfill({ json: { data: status } })
  })
  await page.goto("/kataloger/samlinger")
  await expect(page.getByText("skal opdateres: 11, problemer: 2")).toBeVisible()
  await page.getByText("Vis detaljer pr. profil").click()
  await expect(page.getByText("Daddy (voksen): skal opdateres")).toBeVisible()
  await page.getByRole("button", { name: "Opdater alle profiler" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Opdater" }).click()
  await expect.poll(() => writes.at(-1)?.body).toEqual({ mode: "apply" })
  await expect(page.getByText("Opdaterer")).toBeVisible()
  await expect(page.getByRole("button", { name: "Tjek profilerne" })).toBeDisabled()
})

test("without the host helper the Nuvio-profiler card is not shown", async ({ page }) => {
  await mockApi(page)
  await page.goto("/kataloger/samlinger")
  await expect(page.getByRole("heading", { name: "Samlinger" })).toBeVisible()
  await expect(page.getByText("Nuvio-profiler")).toHaveCount(0)
})
