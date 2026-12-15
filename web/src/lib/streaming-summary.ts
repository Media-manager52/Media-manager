import type { APIPlaybackSession, APIPlaybackShield, APIReadiness } from "@/api/client"

import { viewerLabel } from "./playback"
import { dailyStats } from "./playback-stats"

export type StreamingDay = { label: string; plays: number }

export type ProfileCoverage = {
  profile: string
  label: string
  covered: number
  films: number
  percent: number | null
}

export type StreamingSummary = {
  today: number
  lastSevenDays: number
  days: StreamingDay[]
  latest: { viewer: string; title: string; at: string } | null
  coverage: ProfileCoverage[]
}

export type PlaybackShieldSummary = {
  state: "unknown" | "off" | "idle" | "active"
  label: string
  detail: string
}

const profileNames: Record<string, string> = { main: "Voksen", kids: "Børn og Unge" }

function activityTime(session: APIPlaybackSession): number {
  const time = Date.parse(session.ended_at ?? session.last_activity ?? session.started_at)
  return Number.isNaN(time) ? Number.NEGATIVE_INFINITY : time
}

/** What happened in Nuvio/Stremio is still worth showing after the last stream ends. */
export function summarizeStreaming(history: APIPlaybackSession[], readiness: APIReadiness[], now = new Date()): StreamingSummary {
  const daily = dailyStats(history, 7, now)
  const latestSession = history.reduce<APIPlaybackSession | undefined>((latest, session) => (
    !latest || activityTime(session) > activityTime(latest) ? session : latest
  ), undefined)
  const latestAt = latestSession?.ended_at ?? latestSession?.last_activity ?? latestSession?.started_at

  return {
    today: daily.at(-1)?.plays ?? 0,
    lastSevenDays: daily.reduce((sum, day) => sum + day.plays, 0),
    days: daily.map((day) => ({ label: day.label, plays: day.plays })),
    latest: latestSession && latestAt ? {
      viewer: viewerLabel(latestSession),
      title: latestSession.title || "Ukendt titel",
      at: latestAt,
    } : null,
    coverage: readiness.map((status) => {
      const firstScreen = status.premeasure?.first_screen
      const films = firstScreen?.films ?? 0
      const covered = firstScreen?.covered ?? 0
      return {
        profile: status.profile,
        label: profileNames[status.profile] ?? status.profile,
        covered,
        films,
        percent: films > 0 ? Math.round(Math.max(0, Math.min(1, covered / films)) * 100) : null,
      }
    }),
  }
}

/** Plain-Danish wording for the live shield reported by the playback endpoint. */
export function summarizePlaybackShield(shield?: APIPlaybackShield): PlaybackShieldSummary {
  if (!shield) {
    return { state: "unknown", label: "Ikke oplyst", detail: "Kunne ikke hentes fra serveren." }
  }
  if (!shield.enabled) {
    return { state: "off", label: "Slået fra", detail: "Klargøring kører også, mens nogen ser." }
  }
  if (shield.active) {
    return { state: "active", label: "Holder pause nu", detail: "Klargøring venter, mens nogen ser." }
  }
  return { state: "idle", label: "Slået til", detail: "Klargøring holder pause, når nogen ser." }
}
