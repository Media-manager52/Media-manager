import { describe, expect, it, vi } from "vitest"

import { isStaleBuildError, reloadForNewBuild } from "@/lib/stale-build"

function memory() {
  const values = new Map<string, string>()
  return { getItem: (k: string) => values.get(k) ?? null, setItem: (k: string, v: string) => void values.set(k, v) }
}

describe("stale build reload", () => {
  it("recognises the browsers' failed page-file messages", () => {
    expect(isStaleBuildError(new TypeError("Failed to fetch dynamically imported module: https://x/assets/title-abc.js"))).toBe(true)
    expect(isStaleBuildError(new TypeError("Importing a module script failed."))).toBe(true)
    expect(isStaleBuildError(new Error("error loading dynamically imported module"))).toBe(true)
    expect(isStaleBuildError(new Error("Not found"))).toBe(false)
    expect(isStaleBuildError(undefined)).toBe(false)
  })

  it("reloads once per minute at most", () => {
    const storage = memory()
    const reload = vi.fn()
    expect(reloadForNewBuild(storage, reload, 1_000_000)).toBe(true)
    expect(reloadForNewBuild(storage, reload, 1_030_000)).toBe(false)
    expect(reloadForNewBuild(storage, reload, 1_061_000)).toBe(true)
    expect(reload).toHaveBeenCalledTimes(2)
  })

  it("still reloads when storage is unavailable", () => {
    const reload = vi.fn()
    expect(reloadForNewBuild(undefined, reload, 5)).toBe(true)
    expect(reload).toHaveBeenCalledOnce()
  })
})
