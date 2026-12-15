import { describe, expect, it } from "vitest"

import type { APIMediaStatus } from "@/api/client"
import { libraryFolders, libraryKindParam, librarySortParam, libraryStatusParam, tileStatus } from "@/lib/library-filter"

describe("library filter codes", () => {
  it("maps the Danish URL words to the API's codes", () => {
    expect(libraryKindParam("alle")).toBeUndefined()
    expect(libraryKindParam("film")).toBe("movie")
    expect(libraryKindParam("serier")).toBe("series")
    expect(libraryStatusParam("alle")).toBeUndefined()
    expect(libraryStatusParam("mangler")).toBe("missing")
    expect(libraryStatusParam("handling")).toBe("attention")
    expect(libraryStatusParam("ikke-hentet")).toBe("not_fetched")
    expect(librarySortParam("titel")).toBe("title")
    expect(librarySortParam("senest-tilfoejet")).toBe("added")
    expect(librarySortParam("aar-nyeste")).toBe("year_desc")
    expect(librarySortParam("aar-aeldste")).toBe("year_asc")
  })
})

describe("library folders", () => {
  const roots = [
    { id: "film", name: "Film", media_kind: "movie" as const },
    { id: "boern", name: "Børnefilm", media_kind: "movie" as const },
    { id: "serier", name: "Serier", media_kind: "series" as const },
    { id: "tom", name: "Tom mappe", media_kind: "movie" as const },
  ]
  const counts = [
    { root_id: "film", count: 2 },
    { root_id: "boern", count: 1 },
    { root_id: "serier", count: 1 },
  ]

  it("lists the folders that hold a title, in setup order, with counts", () => {
    expect(libraryFolders(roots, "alle", counts)).toEqual([
      { id: "film", name: "Film", count: 2 },
      { id: "boern", name: "Børnefilm", count: 1 },
      { id: "serier", name: "Serier", count: 1 },
    ])
  })

  it("follows the chosen type and never shows an empty folder", () => {
    expect(libraryFolders(roots, "serier", counts).map((entry) => entry.id)).toEqual(["serier"])
    expect(libraryFolders(roots, "film", counts).map((entry) => entry.id)).toEqual(["film", "boern"])
  })
})

describe("poster status", () => {
  const status = (patch: Partial<APIMediaStatus>): APIMediaStatus => ({ media_id: "1", in_plex: false, missing: 0, attention: false, ...patch })
  it("shows nothing for a complete title and the right label otherwise", () => {
    expect(tileStatus(undefined)).toBeNull()
    expect(tileStatus(status({ in_plex: true }), "movie")).toBeNull()
    expect(tileStatus(status({ attention: true }))?.text).toBe("Kræver handling")
    expect(tileStatus(status({ missing: 1 }), "movie")?.text).toBe("Mangler")
    expect(tileStatus(status({ missing: 1, in_plex: true }), "series")?.text).toBe("Mangler afsnit")
    expect(tileStatus(status({}), "movie")?.text).toBe("Ikke hentet")
  })
})
