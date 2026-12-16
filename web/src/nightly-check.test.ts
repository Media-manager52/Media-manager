import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

import { describe, expect, test } from "vitest"

type NightlyCheck = {
  version: number
  pages: Array<{ name: string; path: string; expect: string[]; viewports?: string[] }>
  api: Array<{ name: string; path: string; status: number }>
}

const root = fileURLToPath(new URL("../..", import.meta.url))
const check = JSON.parse(readFileSync(`${root}/ops/nightly-check.json`, "utf8")) as NightlyCheck
const routesSource = readFileSync(`${root}/web/src/routes.tsx`, "utf8")

// These fixed pages belong to the plex_library module and are hidden in the
// menu when the owner turns "Plex og bibliotek" off under Moduler. They are
// intentionally left out so the nightly check does not fail on a module the
// owner has chosen not to use.
const plexModulePages = new Set([
  "/handling",
  "/bibliotek",
  "/bibliotek/filer",
  "/bibliotek/samlinger",
  "/bibliotek/mangler",
  "/tilfoej",
  "/anmodninger",
  "/arbejde",
  "/kalender",
  "/lister",
])

function fixedPageRoutes(source: string): string[] {
  const routes: string[] = []
  const routePattern = /\{\s*(?:index:\s*true|path:\s*"([^"]+)")([^}]*)\}/g
  for (const match of source.matchAll(routePattern)) {
    const path = match[1] === undefined ? "/" : `/${match[1]}`
    const rest = match[2]
    if (path.includes(":") || path === "/*") continue
    if (rest.includes("<Navigate")) continue
    routes.push(path)
  }
  return routes
}

describe("ops/nightly-check.json", () => {
  test("lists every fixed page in routes.tsx that is not part of the Plex module", () => {
    const expected = fixedPageRoutes(routesSource).filter((path) => !plexModulePages.has(path))
    const listed = new Set(check.pages.map((page) => page.path))
    expect(expected.filter((path) => !listed.has(path)), "missing fixed pages").toEqual([])
    expect(check.pages.map((page) => page.path).filter((path) => !expected.includes(path)), "unknown pages").toEqual([])
  })

  test("uses valid read-only check paths and bounded page texts", () => {
    expect(check.version).toBe(1)
    for (const page of check.pages) {
      expect(page.path.startsWith("/"), page.path).toBe(true)
      expect(page.expect.length, page.path).toBeGreaterThan(0)
      expect(page.expect.length, page.path).toBeLessThanOrEqual(10)
      if (page.viewports !== undefined) expect(page.viewports, page.path).toEqual(["desktop"])
    }
    for (const api of check.api) {
      expect(api.path.startsWith("/api/v1/") || api.path.startsWith("/health/"), api.path).toBe(true)
      expect(api.path.includes("{"), api.path).toBe(false)
      expect(api.status, api.path).toBe(200)
    }
    const duplicatePages = check.pages.map((page) => page.path).filter((path, index, all) => all.indexOf(path) !== index)
    expect(duplicatePages).toEqual([])
    const duplicateApi = check.api.map((api) => api.path).filter((path, index, all) => all.indexOf(path) !== index)
    expect(duplicateApi).toEqual([])
  })
})
