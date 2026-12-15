import { afterEach, describe, expect, it, vi } from "vitest"

import { clampSearchText, loadLibraryPage, matchMediaTitles, maxSearchText, titleMatchBatchLimit } from "@/api/client"

const emptyPage = {
  items: [], total: 0, limit: 120, offset: 0, unknown: 0, folders: [],
  kind_counts: { all: 0, movies: 0, series: 0 }, status_counts: { all: 0, missing: 0, attention: 0, not_fetched: 0 },
}

describe("library search text bound", () => {
  afterEach(() => { vi.unstubAllGlobals() })

  it("clamps by Unicode code point to the server's 200-character limit", () => {
    expect(clampSearchText("a".repeat(250))).toHaveLength(maxSearchText)
    expect(Array.from(clampSearchText("😀".repeat(250)))).toHaveLength(maxSearchText)
  })

  it("sends at most 200 characters for a long pasted library query", async () => {
    let requested = ""
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      requested = String(input)
      return new Response(JSON.stringify({ data: emptyPage }), { status: 200 })
    }))
    await loadLibraryPage({ q: "x".repeat(250), limit: 120, offset: 0 })
    expect(new URL(requested, "http://localhost").searchParams.get("q")).toHaveLength(maxSearchText)
  })
})

describe("batched title guesses", () => {
  afterEach(() => { vi.unstubAllGlobals() })

  it("deduplicates and bounds guesses before sending one request", async () => {
    let body: { kind: string; guesses: Array<{ title: string; year?: number }> } | undefined
    vi.stubGlobal("fetch", vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      body = JSON.parse(String(init?.body)) as typeof body
      return new Response(JSON.stringify({ data: [] }), { status: 200 })
    }))
    const guesses = [
      { title: " Dune ", year: 2021 },
      { title: "dune", year: 2021 },
      ...Array.from({ length: titleMatchBatchLimit + 10 }, (_, index) => ({ title: `Film ${index}` })),
    ]
    await matchMediaTitles("movie", guesses)
    expect(body?.kind).toBe("movie")
    expect(body?.guesses).toHaveLength(titleMatchBatchLimit)
    expect(body?.guesses[0]).toEqual({ title: "Dune", year: 2021 })
    expect(new Set(body?.guesses.map((guess) => `${guess.title}|${guess.year ?? ""}`)).size).toBe(titleMatchBatchLimit)
  })
})
