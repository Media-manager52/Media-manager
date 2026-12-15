import { describe, expect, it } from "vitest"

import type { APIManagedFile } from "@/api/client"
import { fileDate, sortFiles, totalSizeBytes } from "./file-sort"

const file = (overrides: Partial<APIManagedFile>): APIManagedFile => ({
  id: "f", media_id: "m", media_kind: "movie", title: "Film", root_name: "Film", destination_relative: "Film.mkv",
  source_relative: "Film.mkv", plex_visible_target: "/plex/Film.mkv", state: "plex_confirmed", generation: 1,
  plex_confirmed: true, variant: "default", origin: "altmount", quality_profile: "Dansk",
  quality_evidence_state: "unassessed", quality_evidence: {}, ...overrides,
})

describe("sortFiles", () => {
  const files = [
    file({ id: "c", title: "Charlie", source_size_bytes: 500, source_modified_at: "2026-03-01T00:00:00Z" }),
    file({ id: "a", title: "alpha", source_size_bytes: 100, source_modified_at: "2026-01-01T00:00:00Z" }),
    file({ id: "b", title: "Bravo", source_size_bytes: 300, verified_at: "2026-02-01T00:00:00Z" }),
  ]
  const ids = (list: APIManagedFile[]) => list.map((item) => item.id)

  it("sorts by name in both directions without changing the input", () => {
    expect(ids(sortFiles(files, "name", "asc"))).toEqual(["a", "b", "c"])
    expect(ids(sortFiles(files, "name", "desc"))).toEqual(["c", "b", "a"])
    expect(ids(files)).toEqual(["c", "a", "b"])
  })

  it("sorts by size and puts files without size last", () => {
    const withMissing = [...files, file({ id: "d", title: "Delta" })]
    expect(ids(sortFiles(withMissing, "size", "desc"))).toEqual(["c", "b", "a", "d"])
    expect(ids(sortFiles(withMissing, "size", "asc"))).toEqual(["a", "b", "c", "d"])
  })

  it("sorts by date, falling back to verified_at and putting undated files last", () => {
    const withMissing = [...files, file({ id: "d", title: "Delta" })]
    expect(ids(sortFiles(withMissing, "date", "desc"))).toEqual(["c", "b", "a", "d"])
    expect(ids(sortFiles(withMissing, "date", "asc"))).toEqual(["a", "b", "c", "d"])
  })

  it("uses source_modified_at before verified_at for the date", () => {
    expect(fileDate(file({ source_modified_at: "2026-05-01T00:00:00Z", verified_at: "2026-06-01T00:00:00Z" }))).toBe("2026-05-01T00:00:00Z")
    expect(fileDate(file({ verified_at: "2026-06-01T00:00:00Z" }))).toBe("2026-06-01T00:00:00Z")
  })
})

describe("totalSizeBytes", () => {
  it("sums known sizes and ignores missing ones", () => {
    expect(totalSizeBytes([file({ source_size_bytes: 1024 }), file({}), file({ source_size_bytes: 2048 })])).toBe(3072)
    expect(totalSizeBytes([])).toBe(0)
  })
})
