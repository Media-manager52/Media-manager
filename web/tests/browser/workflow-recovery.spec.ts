import { expect, test } from "@playwright/test"

import { ids, mockApi } from "./mock-api"

test("each workflow recovery action explains itself and sends the server's request after confirmation", async ({ page }) => {
  const writes = await mockApi(page)
  await page.goto(`/arbejde/${ids.attention}`)
  await expect(page.getByRole("button", { name: "Flyt til andet bibliotek" })).toBeVisible()
  const cases = [
    { label: "Kontrollér gemt fil igen", path: `/api/v1/workflows/${ids.attention}/reverify-retained-output`, body: { job_id: ids.recoveryJob }, help: "Henter ikke noget nyt" },
    { label: "Undersøg film igen", path: `/api/v1/workflows/${ids.attention}/reinspect-retained-movie`, body: { job_id: ids.recoveryJob }, help: "Henter ikke noget nyt" },
    { label: "Genoplív afviste arkiver", path: `/api/v1/workflows/${ids.attention}/revive-rejected-archives`, body: null, help: "blev afvist som arkiver" },
    { label: "Afklar afsendelse", path: `/api/v1/workflows/${ids.attention}/recover-altmount-submission`, body: null, help: "ikke fik svar" },
  ]
  for (const entry of cases) {
    await page.getByRole("button", { name: entry.label, exact: true }).click()
    const dialog = page.getByRole("dialog")
    await expect(dialog).toContainText(entry.help)
    expect(writes).toHaveLength(cases.indexOf(entry) === 0 ? 0 : cases.indexOf(entry))
    await dialog.getByRole("button", { name: entry.label, exact: true }).click()
    await expect.poll(() => writes.length).toBe(cases.indexOf(entry) + 1)
    expect(writes.at(-1)).toEqual({ method: "POST", path: entry.path, body: entry.body })
    await expect(dialog).toBeHidden()
  }
})

test("relocating a published workflow chooses a library folder before sending it", async ({ page }) => {
  const writes = await mockApi(page)
  const published = {
    id: ids.attention, media_id: ids.movie, media_kind: "movie", title: "Testfilmen", year: 2024, variant: "default", edition: "standard", root_id: ids.root,
    state: "plex_confirmed", revision: 8, terminal_at: "2026-11-03T12:00:00Z", adopted_replacement_confirmation_required: false,
    created_at: "2026-11-01T00:00:00Z", updated_at: "2026-11-03T12:00:00Z",
    available_actions: [{
      action: "relocate_links", operation_id: "relocateWorkflowLinks", method: "POST", path: `/api/v1/workflows/${ids.attention}/relocate-links`, effect: "write", available: true,
      note: "Only library links move; AltMount content is untouched and Plex is not refreshed.",
    }],
  }
  await page.route(`**/api/v1/media/${ids.movie}/detail`, (route) => route.fulfill({ json: { data: {
    media: { id: ids.movie, kind: "movie", title: "Testfilmen", year: 2024, identities: [], metadata: {} },
    workflows: [published], seasons: [], files: [],
  } } }))
  await page.goto(`/bibliotek/${ids.movie}`)
  await page.getByRole("button", { name: "Flyt til andet bibliotek" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText("Selve filen bliver ikke rørt")
  await expect(dialog).toContainText("Plex opdateres ikke automatisk")
  await expect(dialog.getByRole("radio", { name: /Film 4K/ })).toHaveCount(0)
  await expect(dialog.getByRole("radio", { name: /^Film/ })).toBeDisabled()
  await expect(dialog.getByRole("button", { name: "Flyt til andet bibliotek" })).toBeDisabled()
  expect(writes).toEqual([])
  await dialog.getByRole("radio", { name: /Børnefilm/ }).check()
  await dialog.getByRole("button", { name: "Flyt til andet bibliotek" }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0]).toEqual({ method: "POST", path: `/api/v1/workflows/${ids.attention}/relocate-links`, body: { root_id: "root-kids" } })
  await expect(page.getByRole("status").filter({ hasText: "er flyttet til Børnefilm" })).toBeVisible()
})
