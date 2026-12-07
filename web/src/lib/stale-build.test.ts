import { beforeEach, describe, expect, it, vi } from "vitest"

async function fresh() {
  vi.resetModules()
  return await import("@/lib/stale-build")
}

function memory() {
  const values = new Map<string, string>()
  return { getItem: (k: string) => values.get(k) ?? null, setItem: (k: string, v: string) => void values.set(k, v) }
}

describe("stale build reload", () => {
  let isStaleBuildError: Awaited<ReturnType<typeof fresh>>["isStaleBuildError"]
  let reloadForNewBuild: Awaited<ReturnType<typeof fresh>>["reloadForNewBuild"]
  let staleBuildReloadPending: Awaited<ReturnType<typeof fresh>>["staleBuildReloadPending"]
  beforeEach(async () => {
    ;({ isStaleBuildError, reloadForNewBuild, staleBuildReloadPending } = await fresh())
  })

  it("recognises the browsers' failed page-file messages", () => {
    expect(isStaleBuildError(new TypeError("Failed to fetch dynamically imported module: https://x/assets/title-abc.js"))).toBe(true)
    expect(isStaleBuildError(new TypeError("Importing a module script failed."))).toBe(true)
    expect(isStaleBuildError(new Error("error loading dynamically imported module"))).toBe(true)
    expect(isStaleBuildError(new Error("Not found"))).toBe(false)
    expect(isStaleBuildError(undefined)).toBe(false)
  })

  it("reloads once; a page that failed again within a minute shows the error", async () => {
    const storage = memory()
    const reload = vi.fn()
    expect(reloadForNewBuild(storage, reload, 1_000_000)).toBe(true)
    expect(staleBuildReloadPending()).toBe(true)
    // The route error of the same failure waits for that reload.
    expect(reloadForNewBuild(storage, reload, 1_000_001)).toBe(true)
    expect(reload).toHaveBeenCalledOnce()
    // After the reload (a new page) the same failure within a minute is shown.
    ;({ reloadForNewBuild } = await fresh())
    expect(reloadForNewBuild(storage, reload, 1_030_000)).toBe(false)
    expect(reloadForNewBuild(storage, reload, 1_061_000)).toBe(true)
    expect(reload).toHaveBeenCalledTimes(2)
  })

  it("never reloads without session storage, so it cannot loop", () => {
    const reload = vi.fn()
    expect(reloadForNewBuild(undefined, reload, 5)).toBe(false)
    expect(reload).not.toHaveBeenCalled()
  })
})
