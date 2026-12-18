import type { APIPlaybackSession } from "@/api/client"
import { playbackFailureExplanation } from "@/i18n"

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

/** Remaining running time when known ("28 min tilbage"). */
export function remainingTimeText(session: APIPlaybackSession): string {
  if (!session.duration_seconds || session.duration_seconds <= 0 || !session.size_bytes) return ""
  const percent = progressPercent(session)
  const remaining = Math.max(0, ((100 - percent) / 100) * session.duration_seconds)
  if (remaining < 60) return ""
  return `${formatPlayTime(remaining)} tilbage`
}

/** "S1 E2" for an episode. */
export function episodeLabel(session: APIPlaybackSession): string {
  return session.season || session.episode ? `S${session.season ?? 0} E${session.episode ?? 0}` : ""
}

/** Whether a session used a profile-wide shared link instead of a personal viewer link. */
export function isSharedLinkSession(session: Pick<APIPlaybackSession, "viewer">): boolean {
  return !session.viewer
}

/** The person, or which shared link was used. */
export function viewerLabel(session: Pick<APIPlaybackSession, "viewer" | "profile">): string {
  if (session.viewer) return session.viewer
  return session.profile === "kids" ? "Børn (fælles link)" : "Voksen (fælles link)"
}

export function viewerKey(session: APIPlaybackSession): string {
  if (session.viewer_id) return `id:${session.viewer_id}`
  return session.viewer ? `legacy:${session.profile}:${session.viewer}` : viewerLabel(session)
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

/** Plays per viewer label in the history, most first. */
export function playsPerViewer(history: APIPlaybackSession[]): Array<{ name: string; plays: number; seconds: number }> {
  const counts = new Map<string, { name: string; plays: number; seconds: number }>()
  for (const session of history) {
    const name = viewerLabel(session)
    const entry = counts.get(viewerKey(session)) ?? { name, plays: 0, seconds: 0 }
    entry.plays++
    entry.seconds += sessionLength(session)
    counts.set(viewerKey(session), entry)
  }
  return [...counts.values()].sort((a, b) => b.plays - a.plays || a.name.localeCompare(b.name, "da"))
}

type NamedViewerSummary = {
  name: string
  profile: string
  plays: number
  seconds: number
  lastTitle: string
  lastAt: string
}

/** Per-person stats for named viewers only (excludes shared-link sessions). */
export function namedViewerSummaries(history: APIPlaybackSession[]): NamedViewerSummary[] {
  const map = new Map<string, NamedViewerSummary>()
  for (const session of history) {
    if (!session.viewer) continue
    const existing = map.get(viewerKey(session))
    const ep = episodeLabel(session)
    const label = ep ? `${session.title} · ${ep}` : session.title
    if (!existing) {
      map.set(viewerKey(session), {
        name: session.viewer,
        profile: session.profile,
        plays: 1,
        seconds: sessionLength(session),
        lastTitle: label,
        lastAt: session.started_at,
      })
      continue
    }
    existing.plays++
    existing.seconds += sessionLength(session)
    if (Date.parse(session.started_at) > Date.parse(existing.lastAt)) {
      existing.lastTitle = label
      existing.lastAt = session.started_at
    }
  }
  return [...map.values()].sort((a, b) => b.plays - a.plays || a.name.localeCompare(b.name, "da"))
}

type SharedLinkSummary = {
  liveCount: number
  historyCount: number
  labels: Array<{ label: string; count: number }>
  addresses: string[]
}

/** Summarizes any remaining usage of the profile-wide shared links. */
export function sharedLinkSummary(live: APIPlaybackSession[], history: APIPlaybackSession[]): SharedLinkSummary {
  const liveShared = live.filter(isSharedLinkSession)
  const historyShared = history.filter(isSharedLinkSession)
  const byLabel = new Map<string, number>()
  for (const s of historyShared) {
    const label = viewerLabel(s)
    byLabel.set(label, (byLabel.get(label) ?? 0) + 1)
  }
  const addresses = new Set<string>()
  for (const s of [...liveShared, ...historyShared]) {
    if (s.address) addresses.add(s.address)
  }
  return {
    liveCount: liveShared.length,
    historyCount: historyShared.length,
    labels: [...byLabel.entries()].map(([label, count]) => ({ label, count })).sort((a, b) => b.count - a.count),
    addresses: [...addresses].slice(0, 5),
  }
}

/** Adaptive poll interval: quicker while someone watches, calmer when idle. */
export function playbackPollInterval(liveCount: number, view: "section" | "card"): number {
  if (view === "section") return liveCount > 0 ? 5_000 : 15_000
  return liveCount > 0 ? 10_000 : 30_000
}

/** A play counts as seen to the end from this share of the file. */
const watchedToEndPercent = 90

export type WatchedEpisode = { season: number; episode: number; percent: number; lastAt: string }

export type WatchedTitle = {
  key: string
  title: string
  kind: string
  year?: number
  poster?: string
  plays: number
  seconds: number
  lastAt: string
  /** Furthest any play of a movie got, 0-100; 0 when the size is unknown. */
  percent: number
  /** Episodes, oldest season and episode first. Empty for movies. */
  episodes: WatchedEpisode[]
  /** Someone is playing or pausing it right now. */
  live: boolean
  /** How far the live play is, 0-100, and which episode it is. */
  livePercent: number
  liveEpisode?: Pick<WatchedEpisode, "season" | "episode">
}

export type PersonWatchSummary = {
  viewerKey: string
  name: string
  shared: boolean
  plays: number
  seconds: number
  lastAt: string
  live: boolean
  /** What the person watched, most recently watched first. */
  titles: WatchedTitle[]
}

const later = (a: string, b: string) => (Date.parse(a) >= Date.parse(b) ? a : b)

/**
 * Who watched what: per person, the titles they watched with the episodes of
 * each series, newest first. Pass live sessions too, so what someone watches
 * right now shows as such. Plays with no known title count towards the
 * person's plays and time, but are not listed.
 */
export function watchSummaries(history: APIPlaybackSession[]): PersonWatchSummary[] {
  const people = new Map<string, PersonWatchSummary & { byTitle: Map<string, WatchedTitle & { byEpisode: Map<string, WatchedEpisode> }> }>()
  for (const session of history) {
    const name = viewerLabel(session)
    const identity = viewerKey(session)
    let person = people.get(identity)
    if (!person) {
      person = { viewerKey: identity, name, shared: isSharedLinkSession(session), plays: 0, seconds: 0, lastAt: session.started_at, live: false, titles: [], byTitle: new Map() }
      people.set(identity, person)
    }
    const seconds = sessionLength(session)
    const lastAt = session.ended_at ?? session.last_activity
    const live = session.state !== "stopped"
    person.plays++
    person.live ||= live
    person.seconds += seconds
    person.lastAt = later(lastAt, person.lastAt)
    const title = session.title?.trim()
    if (!title) continue
    // TMDB ids ("tmdb:500") are numbered separately for films and series.
    const key = `${session.kind}|${session.imdb || title.toLowerCase()}`
    let entry = person.byTitle.get(key)
    if (!entry) {
      entry = { key, title, kind: session.kind, year: session.year, poster: session.poster, plays: 0, seconds: 0, lastAt, percent: 0, episodes: [], live: false, livePercent: 0, byEpisode: new Map() }
      person.byTitle.set(key, entry)
    }
    entry.plays++
    entry.seconds += seconds
    const wasLive = entry.live
    const prevLastAt = entry.lastAt
    entry.live ||= live
    entry.lastAt = later(lastAt, entry.lastAt)
    entry.poster ||= session.poster
    entry.year ||= session.year
    const percent = progressPercent(session)
    if (live && (!wasLive || Date.parse(lastAt) >= Date.parse(prevLastAt))) {
      entry.livePercent = percent
      entry.liveEpisode = session.season || session.episode ? { season: session.season ?? 0, episode: session.episode ?? 0 } : undefined
    }
    if (session.season || session.episode) {
      const episodeKey = `${session.season ?? 0}|${session.episode ?? 0}`
      const episode = entry.byEpisode.get(episodeKey)
      if (episode) {
        episode.percent = Math.max(episode.percent, percent)
        episode.lastAt = later(lastAt, episode.lastAt)
      } else {
        entry.byEpisode.set(episodeKey, { season: session.season ?? 0, episode: session.episode ?? 0, percent, lastAt })
      }
    } else {
      entry.percent = Math.max(entry.percent, percent)
    }
  }
  return [...people.values()]
    .map(({ byTitle, ...person }) => ({
      ...person,
      titles: [...byTitle.values()]
        .map(({ byEpisode, ...title }) => ({ ...title, episodes: [...byEpisode.values()].sort((a, b) => a.season - b.season || a.episode - b.episode) }))
        .sort((a, b) => Date.parse(b.lastAt) - Date.parse(a.lastAt)),
    }))
    .sort((a, b) => Date.parse(b.lastAt) - Date.parse(a.lastAt) || a.name.localeCompare(b.name, "da"))
}

/** "S1 E1–8, S2 E1–2" or "S3 E2, E5": episodes per season, runs joined. */
export function episodeRanges(episodes: Array<Pick<WatchedEpisode, "season" | "episode">>): string {
  const seasons = new Map<number, number[]>()
  for (const { season, episode } of episodes) {
    const list = seasons.get(season) ?? []
    if (!list.includes(episode)) list.push(episode)
    seasons.set(season, list)
  }
  return [...seasons.entries()]
    .sort(([a], [b]) => a - b)
    .map(([season, list]) => {
      list.sort((a, b) => a - b)
      const runs: string[] = []
      for (let i = 0; i < list.length; ) {
        let j = i
        while (j + 1 < list.length && list[j + 1] === list[j] + 1) j++
        runs.push(j > i ? `E${list[i]}–${list[j]}` : `E${list[i]}`)
        i = j + 1
      }
      return `S${season} ${runs.join(", ")}`
    })
    .join(", ")
}

/** One line on how far a person got: "8 afsnit · S1 E1–8", "Set færdig", "Stoppet ved 37 %". */
export function watchedTitleText(title: WatchedTitle): string {
  if (title.episodes.length > 0) {
    const parts = [`${title.episodes.length} afsnit`, episodeRanges(title.episodes)]
    if (title.live && title.liveEpisode) {
      const where = `nu i S${title.liveEpisode.season} E${title.liveEpisode.episode}`
      parts.push(title.livePercent > 0 ? `${where} ved ${Math.round(title.livePercent)} %` : where)
      return parts.join(" · ")
    }
    const latest = title.episodes.reduce((a, b) => (Date.parse(b.lastAt) > Date.parse(a.lastAt) ? b : a))
    if (latest.percent > 0 && latest.percent < watchedToEndPercent) {
      parts.push(`stoppet i S${latest.season} E${latest.episode} ved ${Math.round(latest.percent)} %`)
    }
    return parts.join(" · ")
  }
  if (title.live) return title.livePercent > 0 ? `Nået til ${Math.round(title.livePercent)} %` : "I gang"
  if (title.percent >= watchedToEndPercent) return "Set færdig"
  if (title.percent > 0) return title.percent < 2 ? "Kun startet" : `Stoppet ved ${Math.round(title.percent)} %`
  return `Set i ${formatPlayTime(title.seconds)}`
}

/** The network an address belongs to: IPv4 /24 or the first four IPv6 groups. */
export function addressNetwork(address: string): string {
  const ip = address.replace(/^\[|\]$/g, "").replace(/:\d+$/, (port) => (address.includes(".") ? "" : port))
  if (ip.includes(".")) return ip.split(".").slice(0, 3).join(".")
  return ip.split(":").slice(0, 4).join(":")
}

/** Networks each person watched from, by viewer name (shared links left out). */
export function networksPerViewer(history: APIPlaybackSession[]): Map<string, number> {
  const networks = new Map<string, Set<string>>()
  for (const session of history) {
    if (!session.viewer || !session.address) continue
    const set = networks.get(session.viewer) ?? new Set<string>()
    set.add(addressNetwork(session.address))
    networks.set(session.viewer, set)
  }
  return new Map([...networks].map(([name, set]) => [name, set.size]))
}

/** From this many networks in a week a personal address looks shared. */
export const sharedAddressNetworks = 4

export type PlaybackExplanation = {
  headline: string
  release?: string
  metrics: string[]
  advice: { tone: "good" | "warn" | "info"; text: string }
}

const sourceExplanation: Record<string, string> = {
  Usenet: "Usenet",
  Bibliotek: "biblioteket",
  Plex: "biblioteket",
}

/**
 * A plain-Danish explanation of what the server knows about one playback:
 * source, release, first-byte wait, current transfer speed and how much of
 * the file the player has read. It cannot see the player's buffer or screen,
 * so low speed is only phrased as a possible cause, never as a fact.
 */
export function explainPlayback(session: APIPlaybackSession): PlaybackExplanation {
  const who = viewerLabel(session)
  const quality = session.quality ? ` i ${session.quality}` : ""
  const source = sourceExplanation[session.source] ?? (session.source ? session.source.toLowerCase() : "ukendt kilde")
  const via = session.indexer ? ` via ${session.indexer}` : ""
  const episode = episodeLabel(session)
  const what = episode ? `${session.title} (${episode})` : session.title
  const headline = `${who} ser ${what}${quality} fra ${source}${via}.`

  const metrics: string[] = []
  if (session.ttfb_ms && session.ttfb_ms > 0) {
    metrics.push(`Første data kom efter ${(session.ttfb_ms / 1000).toFixed(session.ttfb_ms >= 10_000 ? 0 : 1).replace(".", ",")} sekunder.`)
  }
  const size = session.size_bytes ?? 0
  const duration = session.duration_seconds ?? 0
  const needed = size > 0 && duration > 0 ? (size * 8) / duration : 0
  if (session.bits_per_second > 0) metrics.push(`Senest målte overførselshastighed var ${formatBitrate(session.bits_per_second)}.`)
  else if (session.state === "paused") metrics.push("Serveren har ikke sendt data for nylig.")
  if (needed > 0) metrics.push(`Filen kræver cirka ${(needed / 1_000_000).toFixed(needed >= 10_000_000 ? 0 : 1).replace(".", ",")} Mbit/s i gennemsnit.`)
  if (size > 0 && session.position_bytes > 0) {
    const percent = progressPercent(session)
    metrics.push(`Afspilleren er nået cirka ${Math.round(percent)} % ind i filen.`)
  }

  let advice: PlaybackExplanation["advice"] = { tone: "info", text: "Afspilningen er i gang." }
  if (session.failure_code) {
    advice = { tone: "warn", text: playbackFailureExplanation(session.failure_code) }
  } else if (session.state === "paused") {
    advice = { tone: "info", text: "Afspilningen er sat på pause. Der hentes først nye data, når den fortsætter eller bufferen løber tør." }
  } else if (session.state === "stopped") {
    advice = { tone: "info", text: "Afspilningen er stoppet." }
  } else if (needed > 0 && session.bits_per_second > 0 && session.bits_per_second < needed * 0.9 && progressPercent(session) < 90) {
    advice = { tone: "warn", text: "Den senest målte hastighed ser lav ud i forhold til filen. Det kan give hakken, hvis den fortsætter sådan." }
  } else if (session.ttfb_ms != null && session.ttfb_ms > 8000) {
    advice = { tone: "warn", text: "Det tog længere tid at få de første data fra serveren. Det kan mærkes som langsom opstart." }
  } else if (needed > 0 && session.bits_per_second >= needed * 0.9) {
    advice = { tone: "good", text: "Den senest målte hastighed ser tilstrækkelig ud til denne udgivelse." }
  } else if (session.bits_per_second > 0 && session.state === "playing") {
    advice = { tone: "good", text: "Afspilningen kører, og serveren har sendt data for nylig." }
  } else if (session.state === "playing") {
    advice = { tone: "info", text: "Serveren har ikke sendt data for nylig. Det kan være buffer eller pause i afspilleren." }
  }

  return { headline, release: session.release, metrics, advice }
}
