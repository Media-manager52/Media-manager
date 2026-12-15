import { describe, expect, it } from "vitest"
import type { APIPlaybackSession } from "../api/client"
import { dailyStats, diagnose, sourceMix, topTitles } from "./playback-stats"

const session = (overrides: Partial<APIPlaybackSession>): APIPlaybackSession => ({
  id: "x", viewer: "Liv", profile: "kids", kind: "movie", title: "Frost", source: "Usenet", position_bytes: 500, size_bytes: 1000, bytes_sent: 500,
  bits_per_second: 0, state: "stopped", started_at: "2026-12-14T10:00:00", last_activity: "2026-12-14T11:00:00", ...overrides,
})

describe("dailyStats", () => {
  it("fills every day, oldest first, and counts plays, hours and people", () => {
    const now = new Date("2026-12-14T20:00:00")
    const days = dailyStats([
      session({ viewer: "Liv" }),
      session({ viewer: "Far", started_at: "2026-12-14T12:00:00", last_activity: "2026-12-14T12:30:00", ttfb_ms: 9000 }),
      session({ started_at: "2026-12-12T09:00:00", last_activity: "2026-12-12T09:10:00", ttfb_ms: 1000 }),
      session({ started_at: "2026-11-01T09:00:00", last_activity: "2026-11-01T10:00:00" }),
    ], 3, now)
    expect(days.map((d) => d.day)).toEqual(["2026-12-12", "2026-12-13", "2026-12-14"])
    expect(days[2]).toMatchObject({ plays: 2, seconds: 5400, people: 2, slowStarts: 1, startMs: 9000 })
    expect(days[1]).toMatchObject({ plays: 0, seconds: 0, startMs: null })
    expect(days[0]).toMatchObject({ plays: 1, startMs: 1000, slowStarts: 0 })
  })
})

describe("mixes and top titles", () => {
  it("orders sources by watch time and groups a series as one title", () => {
    const history = [
      session({ source: "Bibliotek" }),
      session({ source: "Usenet", last_activity: "2026-12-14T13:00:00" }),
      session({ kind: "series", title: "Bluey", imdb: "tt1", season: 1, episode: 1, viewer: "Liv" }),
      session({ kind: "series", title: "Bluey", imdb: "tt1", season: 1, episode: 2, viewer: "Far" }),
    ]
    expect(sourceMix(history).map((s) => s.name)).toEqual(["Usenet", "Bibliotek"])
    const top = topTitles(history)
    expect(top[0]).toMatchObject({ title: "Frost", plays: 2 })
    expect(top.find((t) => t.title === "Bluey")).toMatchObject({ plays: 2, people: 2 })
  })
})

describe("diagnose", () => {
  it("explains failures, slow starts, slow connections and instant stops", () => {
    const found = diagnose([
      session({ id: "ok" }),
      session({ id: "fail", failure_code: "dead_release", started_at: "2026-12-14T15:00:00" }),
      session({ id: "slow", ttfb_ms: 25000, started_at: "2026-12-14T14:00:00" }),
      session({ id: "net", size_bytes: 6_000_000_000, duration_seconds: 6000, peak_bits_per_second: 4_000_000, position_bytes: 1_000_000_000, started_at: "2026-12-14T13:00:00" }),
      session({ id: "quick", position_bytes: 5, last_activity: "2026-12-14T10:00:30" }),
      session({ id: "admin", failure_code: "terminated_by_admin", started_at: "2026-12-14T09:00:00" }),
    ])
    expect(found.map((d) => d.session.id)).toEqual(["fail", "slow", "net", "quick", "admin"])
    expect(found[0].findings[0]).toMatchObject({ level: "bad", title: "Afspilningen fejlede" })
    expect(found[1].findings[0]).toMatchObject({ level: "bad", title: "Langsom start (25 s)" })
    expect(found[2].findings[0].title).toBe("Forbindelsen var for langsom til filen")
    expect(found[2].findings[0].advice).toContain("8 Mbit/s")
    expect(found[3].findings[0].title).toBe("Stoppede efter få sekunder")
    expect(found[4].findings[0]).toMatchObject({ level: "warn", title: "Stoppet af ejeren" })
  })
})

describe("kidsScreenTime", () => {
  it("adds up each child's watch time per day and leaves adults out", async () => {
    const { kidsScreenTime } = await import("./playback-stats")
    const now = new Date("2026-12-14T20:00:00")
    const result = kidsScreenTime([
      session({ viewer: "Liv", profile: "kids", started_at: "2026-12-14T10:00:00", last_activity: "2026-12-14T11:00:00" }),
      session({ viewer: "Liv", profile: "kids", started_at: "2026-12-13T10:00:00", last_activity: "2026-12-13T10:30:00" }),
      session({ viewer: "Unge", profile: "kids", started_at: "2026-12-14T18:00:00", last_activity: "2026-12-14T18:20:00" }),
      session({ viewer: "Far", profile: "main", started_at: "2026-12-14T10:00:00", last_activity: "2026-12-14T12:00:00" }),
      session({ viewer: "", profile: "kids", started_at: "2026-12-14T10:00:00", last_activity: "2026-12-14T12:00:00" }),
    ], 2, now)
    expect(result.labels).toHaveLength(2)
    expect(result.children.map((c) => c.name)).toEqual(["Liv", "Unge"])
    expect(result.children[0].days).toEqual([1800, 3600])
    expect(result.children[1].total).toBe(1200)
  })
})
