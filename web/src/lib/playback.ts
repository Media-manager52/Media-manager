import type { APIPlaybackSession } from "@/api/client"

/** 0-100: how far into the file the player has read. */
export function progressPercent(session: APIPlaybackSession): number {
  if (!session.size_bytes || session.size_bytes <= 0) return 0
  return Math.max(0, Math.min(100, (session.position_bytes / session.size_bytes) * 100))
}

/** "1 t 12 min", "45 min", "3 min". */
export function formatPlayTime(seconds: number): string {
  const minutes = Math.max(0, Math.round(seconds / 60))
  const hours = Math.floor(minutes / 60)
  if (hours === 0) return `${minutes} min`
  return `${hours} t ${minutes % 60} min`
}

/** "1 t 12 min af 2 t 30 min" when the running time is known, else "48 %". */
export function progressText(session: APIPlaybackSession): string {
  const percent = progressPercent(session)
  if (session.duration_seconds && session.duration_seconds > 0 && session.size_bytes) {
    return `${formatPlayTime((percent / 100) * session.duration_seconds)} af ${formatPlayTime(session.duration_seconds)}`
  }
  return session.size_bytes ? `${Math.round(percent)} %` : ""
}

/** "S1 E2" for an episode. */
export function episodeLabel(session: APIPlaybackSession): string {
  return session.season || session.episode ? `S${session.season ?? 0} E${session.episode ?? 0}` : ""
}

/** The person, or which shared link was used. */
export function viewerLabel(session: Pick<APIPlaybackSession, "viewer" | "profile">): string {
  if (session.viewer) return session.viewer
  return session.profile === "kids" ? "Børn (fælles link)" : "Voksen (fælles link)"
}

/** "24 Mbit/s", "800 kbit/s". */
export function formatBitrate(bits: number): string {
  if (bits >= 1_000_000) return `${(bits / 1_000_000).toFixed(bits >= 10_000_000 ? 0 : 1).replace(".", ",")} Mbit/s`
  if (bits > 0) return `${Math.round(bits / 1000)} kbit/s`
  return ""
}

/** How long a finished session lasted, from its first to its last read. */
export function sessionLength(session: APIPlaybackSession): number {
  const end = session.ended_at ?? session.last_activity
  return Math.max(0, (Date.parse(end) - Date.parse(session.started_at)) / 1000)
}

/** Plays per person in the history, most first. */
export function playsPerViewer(history: APIPlaybackSession[]): Array<{ name: string; plays: number; seconds: number }> {
  const counts = new Map<string, { plays: number; seconds: number }>()
  for (const session of history) {
    const name = viewerLabel(session)
    const entry = counts.get(name) ?? { plays: 0, seconds: 0 }
    entry.plays++
    entry.seconds += sessionLength(session)
    counts.set(name, entry)
  }
  return [...counts.entries()].map(([name, entry]) => ({ name, ...entry })).sort((a, b) => b.plays - a.plays || a.name.localeCompare(b.name, "da"))
}

/** Adaptive poll interval: quicker while someone watches, calmer when idle. */
export function playbackPollInterval(liveCount: number, view: "section" | "card"): number {
  if (view === "section") return liveCount > 0 ? 5_000 : 15_000
  return liveCount > 0 ? 10_000 : 30_000
}
