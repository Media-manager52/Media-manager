import { useQuery } from "@tanstack/react-query"
import { Film, Pause, Play, Tv } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import { loadPlayback, type APIPlaybackSession } from "@/api/client"
import { chipColor, initials } from "@/components/icon-chip"
import { Badge, Card, CardHeader, cx, Empty, ErrorBox, ShowMore, ListSkeleton } from "@/components/ui"
import { formatDateTime, formatRelative } from "@/format"
import { episodeLabel, formatBitrate, formatPlayTime, playbackPollInterval, playsPerViewer, progressPercent, progressText, sessionLength, viewerLabel } from "@/lib/playback"
import { useShowMore } from "@/lib/show-more"

/** A poster, or a quiet placeholder when there is none or it fails to load. */
function Poster({ session, className }: { session: APIPlaybackSession; className?: string }) {
  const [failed, setFailed] = useState(false)
  const Icon = session.kind === "series" ? Tv : Film
  if (!session.poster || failed) {
    return <div aria-hidden className={cx("flex items-center justify-center rounded-lg bg-surface-3 text-text-3", className)}><Icon className="size-6" /></div>
  }
  return <img src={session.poster} alt="" loading="lazy" onError={() => setFailed(true)} className={cx("rounded-lg object-cover shadow-poster", className)} />
}

/** A round badge with the viewer's initials in their own colour. */
function ViewerAvatar({ name, className }: { name: string; className?: string }) {
  // "Voksen (fælles link)" → "VF": only letters count.
  const letters = initials(name.replace(/[^\p{L}\s]/gu, " "))
  return <span aria-hidden className={cx("flex size-7 shrink-0 items-center justify-center rounded-full text-xs font-bold text-white", className)} style={{ background: chipColor(name) }}>{letters}</span>
}

function titleLine(session: APIPlaybackSession): string {
  return [session.year ? String(session.year) : "", episodeLabel(session)].filter(Boolean).join(" · ")
}

/** One live session, the way Plex' dashboard shows a stream. */
function LiveSessionCard({ session }: { session: APIPlaybackSession }) {
  const playing = session.state === "playing"
  const percent = progressPercent(session)
  const viewer = viewerLabel(session)
  return (
    <article className="relative overflow-hidden rounded-2xl border border-line bg-surface p-3" aria-label={`${viewer} ser ${session.title}`}>
      {session.poster ? <div aria-hidden className="pointer-events-none absolute inset-0 scale-110 bg-cover bg-center opacity-[0.12] blur-2xl" style={{ backgroundImage: `url("${session.poster}")` }} /> : null}
      <div className="relative flex gap-4">
        <Poster session={session} className="h-36 w-24 shrink-0" />
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <h3 className="truncate text-base font-semibold" title={session.title}>{session.title}</h3>
              <div className="truncate text-sm text-text-2">{titleLine(session)}</div>
            </div>
            <Badge tone={playing ? "good" : "neutral"} className="shrink-0">
              {playing ? <Play aria-hidden className="size-3 fill-current" /> : <Pause aria-hidden className="size-3" />}
              {playing ? "Spiller" : "Pause"}
            </Badge>
          </div>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {session.quality ? <Badge tone="info">{session.quality}</Badge> : null}
            <Badge>{session.source}</Badge>
            {playing && session.bits_per_second > 0 ? <Badge>{formatBitrate(session.bits_per_second)}</Badge> : null}
          </div>
          <div className="mt-auto flex items-center gap-2 pt-3">
            <ViewerAvatar name={viewer} />
            <div className="min-w-0 text-sm">
              <div className="truncate font-medium">{viewer}</div>
              <div className="truncate text-xs text-text-3">{[session.device, session.address, `startede ${formatRelative(session.started_at)}`].filter(Boolean).join(" · ")}</div>
            </div>
          </div>
        </div>
      </div>
      <div className="relative mt-3">
        <div className="h-1.5 overflow-hidden rounded-full bg-surface-3" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(percent)} aria-label="Hvor langt">
          <div className={cx("h-full rounded-full transition-[width] duration-1000", playing ? "bg-accent" : "bg-text-3")} style={{ width: `${percent}%` }} />
        </div>
        <div className="mt-1 flex justify-between text-xs text-text-3">
          <span>{progressText(session)}</span>
          {session.release ? <span className="ml-3 truncate" title={session.release}>{session.release}</span> : null}
        </div>
      </div>
    </article>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-2xl border border-line bg-surface px-4 py-3">
      <div className="text-xs font-medium uppercase tracking-wide text-text-3">{label}</div>
      <div className="mt-1 text-2xl font-semibold tabular-nums">{value}</div>
    </div>
  )
}

/** System → Afspilning: who watches what right now, and lately. */
export function PlaybackSection() {
  const query = useQuery({
    queryKey: ["playback"],
    queryFn: ({ signal }) => loadPlayback(30, signal),
    refetchInterval: (state) => playbackPollInterval(state.state.data?.live.length ?? 0, "section"),
    refetchIntervalInBackground: false,
  })
  const [person, setPerson] = useState("")
  const live = query.data?.live ?? []
  const history = query.data?.history ?? []
  const people = playsPerViewer(history)
  const filtered = person ? history.filter((session) => viewerLabel(session) === person) : history
  const { shown, remaining, showMore } = useShowMore(filtered, 25)
  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (query.isPending) return <Card><ListSkeleton rows={4} /></Card>
  const bandwidth = live.filter((session) => session.state === "playing").reduce((sum, session) => sum + session.bits_per_second, 0)
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <Stat label="Ser lige nu" value={String(live.length)} />
        <Stat label="Båndbredde" value={formatBitrate(bandwidth) || "0"} />
        <Stat label="Afspilninger, 30 dage" value={String(history.length)} />
        <Stat label="Seere, 30 dage" value={String(people.length)} />
      </div>
      <section aria-label="Ser lige nu">
        <h2 className="mb-3 flex items-center gap-2 text-lg font-semibold">
          {live.length > 0 ? <span aria-hidden className="relative flex size-2.5"><span className="absolute inline-flex size-full animate-ping rounded-full bg-good opacity-60" /><span className="relative inline-flex size-2.5 rounded-full bg-good" /></span> : null}
          Ser lige nu
        </h2>
        {live.length === 0 ? (
          <Card><Empty title="Ingen ser noget lige nu">Når nogen afspiller noget i Stremio eller Nuvio, vises det her med det samme.</Empty></Card>
        ) : (
          <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">{live.map((session) => <LiveSessionCard key={session.id} session={session} />)}</div>
        )}
      </section>
      <Card>
        <CardHeader title="Seneste afspilninger" description="De sidste 30 dage. Giv hver person sin egen adresse under Indstillinger → Stremio og Nuvio, så du kan se, hvem der så hvad." />
        {people.length > 1 ? (
          <div className="flex flex-wrap gap-2 px-5 pb-3" role="group" aria-label="Vis for">
            <button type="button" onClick={() => setPerson("")} aria-pressed={person === ""} className={cx("rounded-full border px-3 py-1 text-sm", person === "" ? "border-accent bg-accent-soft font-medium" : "border-line hover:bg-surface-2")}>Alle</button>
            {people.map((entry) => (
              <button key={entry.name} type="button" onClick={() => setPerson(entry.name)} aria-pressed={person === entry.name} className={cx("inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-sm", person === entry.name ? "border-accent bg-accent-soft font-medium" : "border-line hover:bg-surface-2")}>
                <ViewerAvatar name={entry.name} className="size-5 text-[10px]" />{entry.name}<span className="text-text-3">{entry.plays}</span>
              </button>
            ))}
          </div>
        ) : null}
        {filtered.length === 0 ? <Empty title="Ingen afspilninger endnu" /> : (
          <ul className="divide-y divide-line">
            {shown.map((session) => (
              <li key={session.id + session.started_at} className="flex items-center gap-3 px-5 py-2.5">
                <Poster session={session} className="h-14 w-10 shrink-0" />
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium">{session.title}{episodeLabel(session) ? <span className="text-text-2"> · {episodeLabel(session)}</span> : null}</div>
                  <div className="truncate text-xs text-text-3"><span className="sm:hidden">{viewerLabel(session)} · </span>{[session.quality, session.source, session.device].filter(Boolean).join(" · ")}</div>
                </div>
                <div className="hidden items-center gap-2 sm:flex">
                  <ViewerAvatar name={viewerLabel(session)} className="size-6 text-[10px]" />
                  <span className="w-36 truncate text-sm">{viewerLabel(session)}</span>
                </div>
                <div className="w-32 shrink-0 text-right text-sm">
                  <div title={formatDateTime(session.started_at)}>{formatRelative(session.started_at)}</div>
                  <div className="text-xs text-text-3">{formatPlayTime(sessionLength(session))}</div>
                </div>
              </li>
            ))}
          </ul>
        )}
        <ShowMore remaining={remaining} onClick={showMore} />
      </Card>
    </div>
  )
}

/** On the overview: who watches right now; hidden when nobody does. */
export function NowPlayingCard() {
  const query = useQuery({
    queryKey: ["playback", "live"],
    queryFn: ({ signal }) => loadPlayback(1, signal),
    refetchInterval: (state) => playbackPollInterval(state.state.data?.live.length ?? 0, "card"),
    refetchIntervalInBackground: false,
  })
  const live = query.data?.live ?? []
  if (live.length === 0) return null
  return (
    <Card className="mt-6">
      <CardHeader title={live.length === 1 ? "1 ser lige nu" : `${live.length} ser lige nu`} description="I Stremio og Nuvio." action={<Link to="/system/afspilning" className="text-sm font-medium text-accent-strong hover:underline">Afspilning</Link>} />
      <ul className="grid gap-3 px-5 pb-5 md:grid-cols-2">
        {live.slice(0, 4).map((session) => (
          <li key={session.id}>
            <Link to="/system/afspilning" className="flex items-center gap-3 rounded-xl border border-line p-2 hover:bg-surface-2">
              <Poster session={session} className="h-16 w-11 shrink-0" />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{session.title}{episodeLabel(session) ? ` · ${episodeLabel(session)}` : ""}</div>
                <div className="flex items-center gap-1.5 text-xs text-text-2"><ViewerAvatar name={viewerLabel(session)} className="size-4 text-[8px]" /><span className="truncate">{viewerLabel(session)}</span></div>
                <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-surface-3"><div className={cx("h-full rounded-full", session.state === "playing" ? "bg-accent" : "bg-text-3")} style={{ width: `${progressPercent(session)}%` }} /></div>
              </div>
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  )
}
