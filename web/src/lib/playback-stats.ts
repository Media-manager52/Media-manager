import type { APIPlaybackSession } from "../api/client"
import { sessionLength } from "./playback"

/** One calendar day (local time) of playback. */
export type DayStat = { day: string; label: string; plays: number; seconds: number; people: number; slowStarts: number; startMs: number | null }

const dayKey = (date: Date) => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`

const median = (values: number[]): number | null => {
  if (values.length === 0) return null
  const sorted = [...values].sort((a, b) => a - b)
  const middle = Math.floor(sorted.length / 2)
  return sorted.length % 2 ? sorted[middle] : Math.round((sorted[middle - 1] + sorted[middle]) / 2)
}

/** A start slower than this (ms) counts as a slow start. */
export const slowStartMs = 8000

/** Daily totals for the last `days` days, oldest first, including empty days. */
export function dailyStats(history: APIPlaybackSession[], days: number, now = new Date()): DayStat[] {
  const buckets = new Map<string, { plays: number; seconds: number; people: Set<string>; starts: number[]; slow: number }>()
  const labels = new Map<string, string>()
  for (let offset = days - 1; offset >= 0; offset--) {
    const date = new Date(now.getFullYear(), now.getMonth(), now.getDate() - offset)
    const key = dayKey(date)
    buckets.set(key, { plays: 0, seconds: 0, people: new Set(), starts: [], slow: 0 })
    labels.set(key, date.toLocaleDateString("da-DK", { day: "numeric", month: "short" }))
  }
  for (const session of history) {
    const bucket = buckets.get(dayKey(new Date(session.started_at)))
    if (!bucket) continue
    bucket.plays++
    bucket.seconds += sessionLength(session)
    bucket.people.add(session.viewer_id || session.viewer || "fælles")
    if (session.ttfb_ms != null) {
      bucket.starts.push(session.ttfb_ms)
      if (session.ttfb_ms > slowStartMs) bucket.slow++
    }
  }
  return [...buckets.entries()].map(([day, bucket]) => ({
    day, label: labels.get(day) ?? day, plays: bucket.plays, seconds: bucket.seconds, people: bucket.people.size, slowStarts: bucket.slow, startMs: median(bucket.starts),
  }))
}

export type ShareStat = { name: string; plays: number; seconds: number }

const sourceNames: Record<string, string> = { "": "Ukendt", Bibliotek: "Bibliotek", Usenet: "Usenet", Plex: "Plex" }

/** Plays and watch time per source, biggest first. */
export function sourceMix(history: APIPlaybackSession[]): ShareStat[] {
  return groupBy(history, (session) => sourceNames[session.source] ?? session.source)
}

/** Plays and watch time per quality (2160p, 1080p, ...), biggest first. */
export function qualityMix(history: APIPlaybackSession[]): ShareStat[] {
  return groupBy(history, (session) => session.quality || "Ukendt")
}

function groupBy(history: APIPlaybackSession[], name: (session: APIPlaybackSession) => string): ShareStat[] {
  const totals = new Map<string, ShareStat>()
  for (const session of history) {
    const key = name(session)
    const entry = totals.get(key) ?? { name: key, plays: 0, seconds: 0 }
    entry.plays++
    entry.seconds += sessionLength(session)
    totals.set(key, entry)
  }
  return [...totals.values()].sort((a, b) => b.seconds - a.seconds || b.plays - a.plays || a.name.localeCompare(b.name, "da"))
}

export type TopTitle = { key: string; title: string; poster?: string; kind: string; year?: number; plays: number; seconds: number; people: number }

/** Most watched titles (a series counts as one title), by watch time. */
export function topTitles(history: APIPlaybackSession[], limit = 10): TopTitle[] {
  const titles = new Map<string, TopTitle & { who: Set<string> }>()
  for (const session of history) {
    if (!session.title) continue
    const key = session.imdb || `${session.kind}|${session.title}`
    const entry = titles.get(key) ?? { key, title: session.title, poster: session.poster, kind: session.kind, year: session.year, plays: 0, seconds: 0, people: 0, who: new Set<string>() }
    entry.plays++
    entry.seconds += sessionLength(session)
    entry.who.add(session.viewer_id || session.viewer || "fælles")
    entry.poster ||= session.poster
    entry.year ||= session.year
    titles.set(key, entry)
  }
  return [...titles.values()]
    .map(({ who, ...entry }) => ({ ...entry, people: who.size }))
    .sort((a, b) => b.seconds - a.seconds || b.plays - a.plays)
    .slice(0, limit)
}

export type Finding = { level: "bad" | "warn"; title: string; advice: string }
export type Diagnosis = { session: APIPlaybackSession; findings: Finding[] }

const failureTexts: Record<string, Finding> = {
  terminated_by_admin: { level: "warn", title: "Stoppet af ejeren", advice: "Streamen blev afsluttet fra Afspilning. Personen kan starte igen om to minutter." },
}

/**
 * Stream-tjek: plain-Danish findings for playback that went wrong, newest
 * first. It only reads what the server saw (start time, speed, how far the
 * person got); it cannot see the player's own screen.
 */
export function diagnose(history: APIPlaybackSession[], limit = 20): Diagnosis[] {
  const results: Diagnosis[] = []
  const sorted = [...history].sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at))
  for (const session of sorted) {
    const findings: Finding[] = []
    if (session.failure_code) {
      findings.push(failureTexts[session.failure_code] ?? {
        level: "bad",
        title: "Afspilningen fejlede",
        advice: `Serveren meldte "${session.failure_code}". Prøv et andet valg på listen; kilden kan være i stykker.`,
      })
    }
    if (session.ttfb_ms != null && session.ttfb_ms > slowStartMs) {
      findings.push({
        level: session.ttfb_ms > 20000 ? "bad" : "warn",
        title: `Langsom start (${Math.round(session.ttfb_ms / 1000)} s)`,
        advice: "Filen skulle hentes, før billedet kom. Titler på forsiden gøres klar om natten; andre kan tage lidt tid første gang.",
      })
    }
    const size = session.size_bytes ?? 0
    const duration = session.duration_seconds ?? 0
    const needed = size > 0 && duration > 0 ? (size * 8) / duration : 0
    const peak = session.peak_bits_per_second ?? 0
    const progress = size > 0 ? session.position_bytes / size : 0
    if (needed > 0 && peak > 0 && peak < needed * 0.9 && progress < 0.9) {
      findings.push({
        level: "bad",
        title: "Forbindelsen var for langsom til filen",
        advice: `Filen kræver cirka ${(needed / 1e6).toFixed(0)} Mbit/s, men der kom højst ${(peak / 1e6).toFixed(0)} Mbit/s. Vælg "HD-tv" eller "Mobil" under personens Enhed, så foretrækkes mindre filer.`,
      })
    }
    const seconds = sessionLength(session)
    if (!session.failure_code && seconds > 0 && seconds < 90 && size > 0 && progress < 0.02) {
      findings.push({
        level: "warn",
        title: "Stoppede efter få sekunder",
        advice: "Personen valgte noget andet med det samme. Det kan være forkert sprog, forkert udgave eller en fil, der ikke ville spille.",
      })
    }
    if (findings.length > 0) results.push({ session, findings })
    if (results.length === limit) break
  }
  return results
}

export type ScreenTime = { name: string; days: number[]; total: number }

/**
 * Watch time per child (the kids profile, Unge and Børn) per day for the last
 * `days` days, oldest first. A session counts on the day it started.
 */
export function kidsScreenTime(history: APIPlaybackSession[], days: number, now = new Date()): { labels: string[]; children: ScreenTime[] } {
  const keys: string[] = []
  const labels: string[] = []
  for (let offset = days - 1; offset >= 0; offset--) {
    const date = new Date(now.getFullYear(), now.getMonth(), now.getDate() - offset)
    keys.push(dayKey(date))
    labels.push(date.toLocaleDateString("da-DK", { weekday: "short", day: "numeric" }))
  }
  const index = new Map(keys.map((key, i) => [key, i]))
  const children = new Map<string, ScreenTime>()
  for (const session of history) {
    if (session.profile !== "kids" || !session.viewer) continue
    const day = index.get(dayKey(new Date(session.started_at)))
    if (day === undefined) continue
    const child = children.get(session.viewer) ?? { name: session.viewer, days: Array(days).fill(0), total: 0 }
    const seconds = sessionLength(session)
    child.days[day] += seconds
    child.total += seconds
    children.set(session.viewer, child)
  }
  return { labels, children: [...children.values()].sort((a, b) => b.total - a.total || a.name.localeCompare(b.name, "da")) }
}
