import { describe, expect, it } from "vitest"

import type { APIPlaybackSession, APIReadiness } from "../api/client"
import { summarizePlaybackShield, summarizeStreaming } from "./streaming-summary"

const session = (overrides: Partial<APIPlaybackSession>): APIPlaybackSession => ({
  id: "x", viewer: "Liv", profile: "kids", kind: "movie", title: "Frost", source: "Usenet",
  position_bytes: 10, size_bytes: 100, bytes_sent: 10, bits_per_second: 0, state: "stopped",
  started_at: "2026-12-15T10:00:00", last_activity: "2026-12-15T11:00:00", ...overrides,
})

const readiness = (profile: string, films: number, covered: number): APIReadiness => ({
  profile,
  premeasure: {
    started: "2026-12-15T03:45:00", running: false, total: films, covered, from_library: 0, missing: films - covered,
    covered_tonight: 0, first_screen: { films, covered }, missing_reasons: [], missing_titles: [],
  },
  searches: [],
})

describe("summarizeStreaming", () => {
  it("counts today and the last seven days, names the latest viewer and keeps coverage per profile", () => {
    const result = summarizeStreaming([
      session({ id: "today", viewer: "Liv", title: "Frost", started_at: "2026-12-15T08:00:00", last_activity: "2026-12-15T09:00:00", ended_at: "2026-12-15T09:00:00" }),
      session({ id: "yesterday", viewer: "Far", title: "Bluey", started_at: "2026-12-14T23:00:00", last_activity: "2026-12-14T23:30:00", ended_at: "2026-12-15T00:30:00" }),
      session({ id: "old", started_at: "2026-12-01T10:00:00", last_activity: "2026-12-01T11:00:00" }),
    ], [readiness("main", 20, 15), readiness("kids", 10, 5)], new Date("2026-12-15T18:00:00"))

    expect(result).toMatchObject({ today: 1, lastSevenDays: 2 })
    expect(result.days).toHaveLength(7)
    expect(result.latest).toEqual({ viewer: "Liv", title: "Frost", at: "2026-12-15T09:00:00" })
    expect(result.coverage).toEqual([
      { profile: "main", label: "Voksen", covered: 15, films: 20, percent: 75 },
      { profile: "kids", label: "Børn og Unge", covered: 5, films: 10, percent: 50 },
    ])
  })

  it("shows a shared link as the viewer and leaves missing coverage unmeasured", () => {
    const result = summarizeStreaming([session({ viewer: "", profile: "main" })], [{ profile: "kids", searches: [] }], new Date("2026-12-15T18:00:00"))
    expect(result.latest?.viewer).toBe("Voksen (fælles link)")
    expect(result.coverage).toEqual([{ profile: "kids", label: "Børn og Unge", covered: 0, films: 0, percent: null }])
  })
})

describe("summarizePlaybackShield", () => {
  it.each([
    [{ enabled: false, active: false, live_streams: 0 }, "off", "Slået fra"],
    [{ enabled: true, active: false, live_streams: 0 }, "idle", "Slået til"],
    [{ enabled: true, active: true, live_streams: 1 }, "active", "Holder pause nu"],
    [undefined, "unknown", "Ikke oplyst"],
  ] as const)("explains the shield state %#", (shield, state, label) => {
    expect(summarizePlaybackShield(shield)).toMatchObject({ state, label })
  })
})
