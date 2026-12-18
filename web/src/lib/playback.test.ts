import { describe, expect, it } from "vitest"

import type { APIPlaybackSession } from "@/api/client"
import { episodeLabel, formatBitrate, formatPlayTime, namedViewerSummaries, playbackPollInterval, playsPerViewer, progressPercent, progressText, remainingTimeText, sharedLinkSummary, viewerLabel, episodeRanges, watchedTitleText, watchSummaries } from "@/lib/playback"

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
  it("sums up who watched what, with episode runs per season", () => {
    const at = (hour: number) => `2026-12-08T${String(hour).padStart(2, "0")}:00:00Z`
    const rows = [
      session({ viewer: "Far", profile: "main", kind: "series", title: "Huset på Christianshavn", imdb: "tt1", season: 1, episode: 1, position_bytes: 1000, started_at: at(10), last_activity: at(10) }),
      session({ viewer: "Far", profile: "main", kind: "series", title: "Huset på Christianshavn", imdb: "tt1", season: 1, episode: 2, position_bytes: 1000, started_at: at(11), last_activity: at(11) }),
      session({ viewer: "Far", profile: "main", kind: "series", title: "Huset på Christianshavn", imdb: "tt1", season: 1, episode: 3, position_bytes: 400, started_at: at(12), last_activity: at(12) }),
      session({ viewer: "Far", profile: "main", title: "Sorte Shara", imdb: "tt2", position_bytes: 950, started_at: at(9), last_activity: at(9) }),
      session({ viewer: "Far", profile: "main", title: "", started_at: at(13), last_activity: at(13) }),
      session({ viewer: "B", title: "Frost", position_bytes: 370, started_at: at(8), last_activity: at(8) }),
      session({ viewer: "", profile: "main", title: "Klovn", position_bytes: 5, started_at: at(7), last_activity: at(7) }),
    ]
    const people = watchSummaries(rows.map((row) => ({ ...row, state: "stopped" as const })))
    expect(people.map((p) => p.name)).toEqual(["Far", "B", "Voksen (fælles link)"])
    expect(people[0].live).toBe(false)
    const far = people[0]
    expect(far.plays).toBe(5)
    expect(far.titles.map((t) => t.title)).toEqual(["Huset på Christianshavn", "Sorte Shara"])
    expect(watchedTitleText(far.titles[0])).toBe("3 afsnit · S1 E1–3 · stoppet i S1 E3 ved 40 %")
    expect(watchedTitleText(far.titles[1])).toBe("Set færdig")
    expect(watchedTitleText(people[1].titles[0])).toBe("Stoppet ved 37 %")
    expect(people[2].shared).toBe(true)
    expect(watchedTitleText(people[2].titles[0])).toBe("Kun startet")
  })
  it("shows what someone watches right now", () => {
    const rows = [
      session({ viewer: "Ejer", profile: "main", title: "Dobbeltfejl", imdb: "tt3", position_bytes: 410, state: "playing", started_at: "2026-12-09T19:00:00Z", last_activity: "2026-12-09T19:40:00Z" }),
      session({ viewer: "Ejer", profile: "main", title: "Dobbeltfejl", imdb: "tt3", position_bytes: 60, state: "stopped", started_at: "2026-12-09T18:00:00Z", last_activity: "2026-12-09T18:05:00Z" }),
    ]
    const [owner] = watchSummaries(rows)
    expect(owner.live).toBe(true)
    expect(owner.titles).toHaveLength(1)
    expect(owner.titles[0].live).toBe(true)
    expect(watchedTitleText(owner.titles[0])).toBe("Nået til 41 %")
    // A rewatch shows where the live play is, not the earlier finished one.
    const [again] = watchSummaries([rows[0], { ...rows[1], position_bytes: 980 }])
    expect(watchedTitleText(again.titles[0])).toBe("Nået til 41 %")
    // A live session ordered after a stopped session with a newer timestamp keeps its live progress.
    const [liveAfterNewerStopped] = watchSummaries([
      session({ viewer: "Far", title: "Film", imdb: "tt1", state: "stopped", ended_at: "2026-12-10T21:00:00Z", position_bytes: 950, size_bytes: 1000 }),
      session({ viewer: "Far", title: "Film", imdb: "tt1", state: "playing", last_activity: "2026-12-10T20:55:00Z", position_bytes: 410, size_bytes: 1000 }),
    ])
    expect(liveAfterNewerStopped.titles[0].live).toBe(true)
    expect(liveAfterNewerStopped.titles[0].livePercent).toBe(41)
    // A TMDB film and series with the same number stay apart.
    const [mixed] = watchSummaries([
      session({ viewer: "Far", title: "Film", imdb: "tmdb:500", state: "stopped" }),
      session({ viewer: "Far", title: "Serie", kind: "series", imdb: "tmdb:500", season: 1, episode: 1, state: "stopped" }),
    ])
    expect(mixed.titles).toHaveLength(2)
  })
  it("writes episode runs compactly", () => {
    expect(episodeRanges([{ season: 1, episode: 2 }, { season: 1, episode: 24 }, { season: 1, episode: 23 }, { season: 2, episode: 1 }])).toBe("S1 E2, E23–24, S2 E1")
    expect(episodeRanges([{ season: 34, episode: 47 }])).toBe("S34 E47")
  })
})

it("keeps deleted viewers, namesakes and unassigned legacy history separate", () => {
  const rows = [session({ viewer_id: "one" }), session({ viewer_id: "two" }), session(), session({ viewer: "Renamed", viewer_id: "two" })]
  expect(watchSummaries(rows)).toHaveLength(3)
  expect(playsPerViewer(rows)).toHaveLength(3)
  expect(namedViewerSummaries(rows)).toHaveLength(3)
})

describe("networksPerViewer", () => {
  it("counts networks, not single addresses, per person", async () => {
    const { networksPerViewer, addressNetwork } = await import("./playback")
    expect(addressNetwork("203.0.113.5")).toBe("203.0.113")
    expect(addressNetwork("2001:db8:1:2:3:4:5:6")).toBe("2001:db8:1:2")
    const counts = networksPerViewer([
      session({ viewer: "Liv", address: "203.0.113.5" }),
      session({ viewer: "Liv", address: "203.0.113.77" }),
      session({ viewer: "Liv", address: "198.51.100.1" }),
      session({ viewer: "", address: "192.0.2.1" }),
    ])
    expect(counts.get("Liv")).toBe(2)
    expect(counts.has("")).toBe(false)
  })
})

describe("explainPlayback", () => {
  it("explains a healthy usenet playback in plain Danish", async () => {
    const { explainPlayback } = await import("@/lib/playback")
    const explanation = explainPlayback(session({
      viewer: "Mikkel", profile: "main", title: "Testfilmen", source: "Usenet", quality: "1080p",
      release: "Testfilmen.2024.1080p-GRP", indexer: "NZBgeek", size_bytes: 4_000_000_000,
      duration_seconds: 6000, position_bytes: 1_000_000_000, bits_per_second: 20_000_000,
      peak_bits_per_second: 20_000_000, ttfb_ms: 1200,
    }))
    expect(explanation.headline).toBe("Mikkel ser Testfilmen i 1080p fra Usenet via NZBgeek.")
    expect(explanation.metrics).toContain("Første data kom efter 1,2 sekunder.")
    expect(explanation.metrics).toContain("Senest målte overførselshastighed var 20 Mbit/s.")
    expect(explanation.metrics).toContain("Afspilleren er nået cirka 25 % ind i filen.")
    expect(explanation.advice.tone).toBe("good")
    expect(explanation.advice.text).toBe("Den senest målte hastighed ser tilstrækkelig ud til denne udgivelse.")
  })
  it("warns when the live speed is below what the file needs", async () => {
    const { explainPlayback } = await import("@/lib/playback")
    const explanation = explainPlayback(session({
      size_bytes: 6_000_000_000, duration_seconds: 6000, position_bytes: 500_000_000, bits_per_second: 4_000_000,
    }))
    expect(explanation.advice.tone).toBe("warn")
    expect(explanation.advice.text).toContain("Den senest målte hastighed ser lav ud")
  })
  it("explains library playback, pause and failures without inventing data", async () => {
    const { explainPlayback } = await import("@/lib/playback")
    const library = explainPlayback(session({ title: "Frost", source: "Bibliotek", release: undefined, indexer: undefined, quality: undefined, duration_seconds: undefined, position_bytes: 0 }))
    expect(library.headline).toBe("Liv ser Frost fra biblioteket.")
    expect(library.metrics).toEqual([])
    const paused = explainPlayback(session({ state: "paused" }))
    expect(paused.metrics).toContain("Serveren har ikke sendt data for nylig.")
    expect(paused.advice.tone).toBe("info")
    expect(paused.advice.text).toContain("pause, buffering eller at afspilleren venter")
    const stopped = explainPlayback(session({ state: "stopped", failure_code: "terminated_by_admin" }))
    expect(stopped.advice.text).toContain("stoppet fra Afspilning")
    const limited = explainPlayback(session({ state: "stopped", failure_code: "concurrent_stream_limit" }))
    expect(limited.advice.text).toContain("Grænsen for samtidige afspilninger")
    const buffered = explainPlayback(session({ state: "playing", bits_per_second: 0, size_bytes: 1_000_000_000, duration_seconds: 3600 }))
    expect(buffered.advice.text).toContain("har ikke sendt data for nylig")
    expect(buffered.advice.tone).toBe("info")
    const seeked = explainPlayback(session({ size_bytes: 1_000_000_000, position_bytes: 500_000_000, bytes_sent: 50_000_000, bits_per_second: 20_000_000, duration_seconds: 3600 }))
    expect(seeked.metrics).toContain("Afspilleren er nået cirka 50 % ind i filen.")
    expect(seeked.metrics.join(" ")).not.toContain("læst")
    const slowStart = explainPlayback(session({ ttfb_ms: 12_000, bits_per_second: 20_000_000, size_bytes: 1_000_000_000, duration_seconds: 3600, position_bytes: 100_000_000 }))
    expect(slowStart.advice.tone).toBe("warn")
    expect(slowStart.advice.text).toContain("langsom opstart")
  })
})
