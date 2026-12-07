import { describe, expect, it } from "vitest"

import type { APIPlaybackSession } from "@/api/client"
import { episodeLabel, formatBitrate, formatPlayTime, namedViewerSummaries, playbackPollInterval, playsPerViewer, progressPercent, progressText, remainingTimeText, sharedLinkSummary, viewerLabel } from "@/lib/playback"

const session = (over: Partial<APIPlaybackSession> = {}): APIPlaybackSession => ({
  id: "x", viewer: "Liv", profile: "kids", kind: "movie", title: "Frost", source: "Usenet", position_bytes: 500, size_bytes: 1000, bytes_sent: 500,
  bits_per_second: 0, state: "playing", started_at: "2026-12-05T10:00:00Z", last_activity: "2026-12-05T10:30:00Z", ...over,
})

describe("playback dashboard", () => {
  it("shows progress as time when the running time is known", () => {
    expect(progressPercent(session())).toBe(50)
    expect(progressText(session({ duration_seconds: 6000 }))).toBe("50 min af 1 t 40 min")
    expect(progressText(session())).toBe("50 %")
    expect(progressText(session({ size_bytes: 0 }))).toBe("")
  })
  it("names viewers, episodes and speeds in Danish", () => {
    expect(viewerLabel(session())).toBe("Liv")
    expect(viewerLabel(session({ viewer: "", profile: "main" }))).toBe("Voksen (fælles link)")
    expect(episodeLabel(session({ season: 1, episode: 2 }))).toBe("S1 E2")
    expect(episodeLabel(session())).toBe("")
    expect(formatBitrate(24_400_000)).toBe("24 Mbit/s")
    expect(formatBitrate(2_500_000)).toBe("2,5 Mbit/s")
    expect(formatBitrate(0)).toBe("")
    expect(formatPlayTime(4320)).toBe("1 t 12 min")
  })
  it("counts plays per person", () => {
    expect(playsPerViewer([session(), session(), session({ viewer: "Mommy", profile: "main" })])).toEqual([
      { name: "Liv", plays: 2, seconds: 3600 },
      { name: "Mommy", plays: 1, seconds: 1800 },
    ])
  })
  it("separates named viewer summaries from shared-link sessions and computes remaining time", () => {
    const rows = [
      session({ viewer: "Liv", profile: "kids", title: "Frost", started_at: "2026-12-05T10:00:00Z", last_activity: "2026-12-05T10:30:00Z" }),
      session({ viewer: "", profile: "main", title: "Klovn", address: "203.0.113.9", started_at: "2026-12-05T11:00:00Z", last_activity: "2026-12-05T11:20:00Z" }),
    ]
    const named = namedViewerSummaries(rows)
    expect(named).toHaveLength(1)
    expect(named[0].name).toBe("Liv")
    const shared = sharedLinkSummary([], rows)
    expect(shared.historyCount).toBe(1)
    expect(shared.addresses).toEqual(["203.0.113.9"])
    expect(remainingTimeText(session({ duration_seconds: 6000, position_bytes: 500, size_bytes: 1000 }))).toBe("50 min tilbage")
  })
  it("slows polling when nobody is watching", () => {
    expect(playbackPollInterval(1, "section")).toBe(5_000)
    expect(playbackPollInterval(0, "section")).toBe(15_000)
    expect(playbackPollInterval(2, "card")).toBe(10_000)
    expect(playbackPollInterval(0, "card")).toBe(30_000)
  })
})
