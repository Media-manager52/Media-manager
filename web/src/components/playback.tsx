import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Activity, Clock, Film, Gauge, Link2Off, MessageSquare, Radio, RefreshCw, ShieldAlert, Trash2, Tv, Users, X } from "lucide-react"
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import { clearSharedPlaybackHistory, loadLivePlayback, loadPlayback, rotateStremioViewer, terminatePlayback, type APIPlaybackSession, type APIStremioViewer } from "@/api/client"
import { chipColor, initials } from "@/components/icon-chip"
import { PlaybackStats } from "@/components/playback-stats"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader, cx, Dialog, Empty, ErrorBox, ListSkeleton, SearchField, ShowMore } from "@/components/ui"
import { formatBytes, formatDateTime, formatRelative } from "@/format"
import { errorMessage, playbackFailureExplanation } from "@/i18n"
import {
  episodeLabel,
  explainPlayback,
  formatBitrate,
  formatPlayTime,
  isSharedLinkSession,
  namedViewerSummaries,
  playbackPollInterval,
  progressPercent,
  progressText,
  remainingTimeText,
  sessionLength,
  sharedLinkSummary,
  viewerKey,
  viewerLabel,
  watchedTitleText,
  watchSummaries,
  type PersonWatchSummary,
  type WatchedTitle,
} from "@/lib/playback"
import { useShowMore } from "@/lib/show-more"

/** A poster, or a quiet placeholder when there is none or it fails to load. */
function Poster({ session, className }: { session: APIPlaybackSession; className?: string }) {
  const [failed, setFailed] = useState(false)
  const Icon = session.kind === "message" ? MessageSquare : session.kind === "series" ? Tv : Film
  if (!session.poster || failed) {
    return (
      <div aria-hidden className={cx("flex items-center justify-center rounded-xl border border-line/70 bg-surface-3 text-text-3", className)}>
        <Icon className="size-6" />
      </div>
    )
  }
  return <img src={session.poster} alt="" loading="lazy" onError={() => setFailed(true)} className={cx("rounded-xl object-cover shadow-poster ring-1 ring-black/10", className)} />
}

/** A small poster for a title in the overview. */
function TitlePoster({ title }: { title: WatchedTitle }) {
  const [failed, setFailed] = useState(false)
  const Icon = title.kind === "series" ? Tv : Film
  if (!title.poster || failed) {
    return (
      <div aria-hidden className="flex h-12 w-8 shrink-0 items-center justify-center rounded-md border border-line/70 bg-surface-3 text-text-3">
        <Icon className="size-4" />
      </div>
    )
  }
  return <img src={title.poster} alt="" loading="lazy" onError={() => setFailed(true)} className="h-12 w-8 shrink-0 rounded-md object-cover ring-1 ring-black/10" />
}

/** One person: what they watched in the period, newest first. */
function PersonWatchCard({ person, selected, onSelect }: { person: PersonWatchSummary; selected: boolean; onSelect: () => void }) {
  const [expanded, setExpanded] = useState(false)
  const titles = expanded ? person.titles : person.titles.slice(0, 4)
  const hidden = person.titles.length - titles.length
  return (
    <div className={cx("flex min-w-0 flex-col rounded-xl border bg-surface transition-colors", selected ? "border-accent bg-accent-soft/40 shadow-sm" : "border-line")}>
      <button
        type="button"
        aria-pressed={selected}
        onClick={onSelect}
        title={selected ? "Vis alle personer i listen nedenfor" : `Vis kun ${person.name} i listen nedenfor`}
        className="flex items-center gap-3 rounded-t-xl p-3 text-left transition-colors hover:bg-surface-2"
      >
        <ViewerAvatar name={person.name} shared={person.shared} className="size-9 text-xs" />
        <div className="min-w-0 flex-1">
          <div className="flex items-center justify-between gap-2">
            <span className={cx("break-words text-sm", person.shared ? "font-medium text-text-2" : "font-semibold")}>{person.name}</span>
            <span className="tabular shrink-0 rounded-full bg-surface-2 px-2 py-0.5 text-xs font-medium text-text-2" title="Afspilninger">{person.plays}</span>
          </div>
          <div className="mt-0.5 flex items-center gap-1 text-xs text-text-3">
            <Clock aria-hidden className="size-3 shrink-0" />
            <span className="truncate" title={formatDateTime(person.lastAt)}>{formatPlayTime(person.seconds)} · {person.live ? "ser lige nu" : `senest ${formatRelative(person.lastAt)}`}</span>
          </div>
        </div>
      </button>
      {titles.length > 0 ? (
        <ul aria-label={`${person.name} har set`} className="flex-1 divide-y divide-line/70 border-t border-line/70">
          {titles.map((title) => (
            <li key={title.key} className="flex items-center gap-2.5 px-3 py-2">
              <TitlePoster title={title} />
              <div className="min-w-0 flex-1">
                <div className="flex items-baseline justify-between gap-2">
                  <span className="line-clamp-2 break-words text-sm font-medium" title={title.title}>{title.title}</span>
                  {title.live ? (
                    <Badge tone="good" className="shrink-0 px-1.5 py-0 text-[10px]">Ser nu</Badge>
                  ) : (
                    <span className="shrink-0 text-[11px] text-text-3" title={formatDateTime(title.lastAt)}>{formatRelative(title.lastAt)}</span>
                  )}
                </div>
                <div className="line-clamp-2 break-words text-xs text-text-2" title={watchedTitleText(title)}>{watchedTitleText(title)}</div>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
      {person.titles.length > 4 ? (
        <button type="button" onClick={() => setExpanded(!expanded)} className="min-h-10 border-t border-line/70 px-3 py-2 text-left text-xs font-medium text-accent-strong hover:bg-surface-2">
          {expanded ? "Vis færre" : hidden === 1 ? "Vis 1 titel mere" : `Vis ${hidden} titler mere`}
        </button>
      ) : null}
    </div>
  )
}

/** A round badge with the viewer's initials in their own colour. */
function ViewerAvatar({ name, shared = false, className }: { name: string; shared?: boolean; className?: string }) {
  // "Voksen (fælles link)" → "VF": only letters count.
  const letters = initials(name.replace(/[^\p{L}\s]/gu, " "))
  return (
    <span
      aria-hidden
      className={cx(
        "flex size-7 shrink-0 items-center justify-center rounded-full text-xs font-bold shadow-sm",
        shared ? "border border-line bg-surface-3 text-text-2" : "text-white",
        className,
      )}
      style={shared ? undefined : { background: chipColor(name) }}
    >
      {letters}
    </span>
  )
}

function titleLine(session: APIPlaybackSession): string {
  return [session.year ? String(session.year) : "", episodeLabel(session)].filter(Boolean).join(" · ")
}

/** One live session, styled like a dedicated media-room stream monitor. */
function LiveSessionCard({ session, onStop }: { session: APIPlaybackSession; onStop: () => void }) {
  const playing = session.state === "playing"
  const message = session.kind === "message"
  const percent = progressPercent(session)
  const viewer = viewerLabel(session)
  const shared = isSharedLinkSession(session)
  const subtitle = message ? "" : titleLine(session)
  const remaining = remainingTimeText(session)
  const bitrate = !message && playing && session.bits_per_second > 0 ? formatBitrate(session.bits_per_second) : ""
  return (
    <article
      className={cx(
        "group relative flex min-w-0 flex-col justify-between overflow-hidden rounded-2xl border bg-surface p-4 shadow-card transition-colors",
        message ? "border-warn/35" : playing ? "border-good/35" : "border-line",
      )}
      aria-label={`${viewer} ser ${session.title}`}
    >
      {playing && !message ? <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 h-0.5 bg-gradient-to-r from-good/20 via-good to-good/20" /> : null}
      {session.poster ? (
        <div
          aria-hidden
          className="pointer-events-none absolute inset-0 scale-110 bg-cover bg-center opacity-[0.14] blur-2xl transition-opacity group-hover:opacity-[0.18]"
          style={{ backgroundImage: `url("${session.poster}")` }}
        />
      ) : null}
      <div className="relative flex gap-4">
        <Poster session={session} className="h-36 w-24 shrink-0" />
        <div className="flex min-w-0 flex-1 flex-col">
          <div className="flex items-start justify-between gap-2.5">
            <div className="min-w-0">
              <h3 className="truncate text-base font-semibold leading-snug" title={session.title}>{session.title}</h3>
              {subtitle ? <div className="mt-0.5 truncate text-sm text-text-2">{subtitle}</div> : null}
            </div>
            <Badge tone={message ? "warn" : playing ? "good" : "warn"} className="shrink-0 px-2.5 py-0.5">
              {message ? (
                <MessageSquare aria-hidden className="size-3" />
              ) : playing ? (
                <span aria-hidden className="relative flex size-2">
                  <span className="absolute inline-flex size-full animate-ping rounded-full bg-good opacity-60" />
                  <span className="relative inline-flex size-2 rounded-full bg-good" />
                </span>
              ) : (
                <Clock aria-hidden className="size-3" />
              )}
              {message ? "Besked" : playing ? "Spiller" : "Ingen overførsel"}
            </Badge>
          </div>
          <div className="mt-2.5 flex flex-wrap gap-1.5">
            {session.quality ? <Badge tone="info">{session.quality}</Badge> : null}
            <Badge>{session.source}</Badge>
            {bitrate ? <Badge tone="good">{bitrate}</Badge> : null}
          </div>
          <div className="mt-auto flex items-center gap-2.5 pt-3.5">
            <ViewerAvatar name={viewer} shared={shared} className="size-8" />
            <div className="min-w-0 flex-1 text-sm">
              <div className="flex items-center gap-1.5">
                <span className="truncate font-semibold">{viewer}</span>
              </div>
              <div className="truncate text-xs text-text-3" title={session.address || undefined}>
                {[session.device, `startede ${formatRelative(session.started_at)}`].filter(Boolean).join(" · ")}
              </div>
            </div>
          </div>
        </div>
      </div>
      {!message ? (
        <div className="relative mt-4 border-t border-line/70 pt-3">
          <div
            className="h-2 overflow-hidden rounded-full bg-surface-3"
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(percent)}
            aria-label="Hvor langt"
          >
            <div
              className={cx("h-full rounded-full transition-[width] duration-700", playing ? "bg-accent" : "bg-text-3")}
              style={{ width: `${percent}%` }}
            />
          </div>
          <div className="mt-1.5 flex items-center justify-between gap-3 text-xs text-text-3">
            <span className="shrink-0 font-medium text-text-2">
              {[progressText(session), remaining].filter(Boolean).join(" · ")}
            </span>
            {session.release ? <span className="min-w-0 truncate" title={session.release}>{session.release}</span> : null}
          </div>
        </div>
      ) : null}
      {!message ? (() => {
        const explanation = explainPlayback(session)
        const toneClass = explanation.advice.tone === "good" ? "border-good/25 bg-good-soft/60" : explanation.advice.tone === "warn" ? "border-warn/30 bg-warn-soft/60" : "border-line bg-surface-2/70"
        return (
          <section aria-label="Sådan går afspilningen" className="relative mt-3 rounded-xl border border-line/80 bg-surface-2/50 px-3 py-2.5 text-xs">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-text-3">Sådan går afspilningen</div>
            <p className="mt-1 break-words text-[13px] font-medium leading-snug text-text">{explanation.headline}</p>
            {explanation.release ? <p className="mt-0.5 break-all font-mono text-[11px] text-text-3">{explanation.release}</p> : null}
            {explanation.metrics.length > 0 ? (
              <ul className="mt-1.5 space-y-0.5 text-text-2">
                {explanation.metrics.map((line) => <li key={line} className="flex gap-1.5"><span aria-hidden>·</span><span>{line}</span></li>)}
              </ul>
            ) : null}
            <p className={cx("mt-2 rounded-lg border px-2.5 py-1.5 leading-relaxed", toneClass, explanation.advice.tone === "good" ? "text-good" : explanation.advice.tone === "warn" ? "text-warn" : "text-text-2")}>{explanation.advice.text}</p>
          </section>
        )
      })() : null}
      {message && session.failure_code ? (
        <p role="status" className="relative mt-3 rounded-xl border border-warn/30 bg-warn-soft/60 px-3 py-2 text-xs leading-relaxed text-warn">
          {playbackFailureExplanation(session.failure_code)}
        </p>
      ) : null}
      <div className="relative mt-3 flex justify-end">
        <Button className="h-8 text-xs text-bad" variant="secondary" onClick={onStop}>Afslut stream</Button>
      </div>
    </article>
  )
}

function MetricCard({ label, value, detail, icon, liveDot }: { label: string; value: string; detail: string; icon: ReactNode; liveDot?: boolean }) {
  return (
    <div className="relative overflow-hidden rounded-2xl border border-line bg-surface p-4 shadow-card">
      <div className="flex items-center justify-between gap-2 text-xs font-medium text-text-2">
        <span className="inline-flex items-center gap-1.5">
          {liveDot ? (
            <span aria-hidden className="relative flex size-2">
              <span className="absolute inline-flex size-full animate-ping rounded-full bg-good opacity-75" />
              <span className="relative inline-flex size-2 rounded-full bg-good" />
            </span>
          ) : null}
          {label}
        </span>
        <span aria-hidden className="flex size-7 items-center justify-center rounded-lg bg-surface-2 text-text-2">{icon}</span>
      </div>
      <div className="tabular mt-2 text-2xl font-semibold tracking-tight sm:text-3xl">{value}</div>
      <div className="mt-1 break-words text-xs leading-relaxed text-text-3">{detail}</div>
    </div>
  )
}

export type DayWindow = "1" | "7" | "30" | "90"

const windowLabels: Record<DayWindow, string> = {
  "1": "24 timer",
  "7": "7 dage",
  "30": "30 dage",
  "90": "90 dage",
}

/** Afspilning: who watches what right now, per-person overview, and history. */
export function PlaybackSection({ days = "7" }: { days?: DayWindow }) {
  const toast = useToast()
  const queryClient = useQueryClient()
  const [person, setPerson] = useState("")
  const [search, setSearch] = useState("")
  const [confirmClearShared, setConfirmClearShared] = useState(false)
  const [newAddress, setNewAddress] = useState<APIStremioViewer | null>(null)

  const query = useQuery({
    queryKey: ["playback", Number(days)],
    queryFn: ({ signal }) => loadPlayback(Number(days), signal),
    refetchInterval: (state) => playbackPollInterval(state.state.data?.live.length ?? 0, "section"),
    refetchIntervalInBackground: false,
  })

  const [stopping, setStopping] = useState<APIPlaybackSession | null>(null)
  const stop = useMutation({
    mutationFn: terminatePlayback,
    onSuccess: () => {
      setStopping(null)
      toast("good", "Streamen er afsluttet.")
    },
    onError: (error) => toast("bad", errorMessage(error)),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["playback"] }),
  })

  const clearShared = useMutation({
    mutationFn: () => clearSharedPlaybackHistory(),
    onSuccess: ({ removed }) => {
      setConfirmClearShared(false)
      if (person.includes("fælles link")) setPerson("")
      void queryClient.invalidateQueries({ queryKey: ["playback"] })
      toast("good", removed === 1 ? "1 gammel fælles-link afspilning er fjernet." : `${removed} gamle fælles-link afspilninger er fjernet.`)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })

  const rotate = useMutation({
    mutationFn: rotateStremioViewer,
    onSuccess: (viewer) => {
      setNewAddress(viewer)
      void queryClient.invalidateQueries({ queryKey: ["playback"] })
      void queryClient.invalidateQueries({ queryKey: ["stremio-viewers"] })
      toast("good", `Ny adresse til ${viewer.name} er lavet.`)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })

  const live = query.data?.live ?? []
  const history = query.data?.history ?? []
  const sharingAlerts = query.data?.sharing_alerts ?? []
  const needle = search.trim().toLowerCase()
  const filtered = history.filter((session) => {
    if (person && viewerKey(session) !== person) return false
    if (!needle) return true
    const haystack = [session.title, viewerLabel(session), session.device ?? "", session.quality ?? "", session.release ?? ""].join(" ").toLowerCase()
    return haystack.includes(needle)
  })
  const { shown, remaining, showMore } = useShowMore(filtered, 25)

  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (query.isPending) return <Card><ListSkeleton rows={5} /></Card>

  const namedPeople = namedViewerSummaries(history)
  const people = watchSummaries([...live, ...history])
  const personLabel = people.find((entry) => entry.viewerKey === person)?.name ?? "den valgte person"
  const shared = sharedLinkSummary(live, history)

  const playingCount = live.filter((session) => session.state === "playing").length
  const pausedCount = live.length - playingCount
  const bandwidth = live.filter((session) => session.state === "playing").reduce((sum, session) => sum + session.bits_per_second, 0)
  const liveBytes = live.reduce((sum, session) => sum + session.bytes_sent, 0)
  const totalSeconds = history.reduce((sum, session) => sum + sessionLength(session), 0)

  const liveDetail = live.length === 0
    ? "Ingen aktive streams lige nu"
    : pausedCount === 0
      ? `${playingCount} spiller aktivt`
      : `${playingCount} spiller · ${pausedCount} uden aktiv overførsel`

  const bandwidthDetail = liveBytes > 0 ? `${formatBytes(liveBytes)} streamet i aktive sessioner` : "Ingen aktiv overførsel"
  const playsDetail = totalSeconds > 0 ? `${formatPlayTime(totalSeconds)} set i perioden` : `Ingen registreret spilletid (${windowLabels[days]})`
  const viewersDetail = shared.liveCount + shared.historyCount > 0
    ? `${shared.liveCount + shared.historyCount} på fælles link`
    : namedPeople.length > 0
      ? "Alle bruger personligt link"
      : "Ingen seere i perioden"

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-3.5 lg:grid-cols-4">
        <MetricCard label="Ser lige nu" value={String(live.length)} detail={liveDetail} liveDot={playingCount > 0} icon={<Radio className="size-4" />} />
        <MetricCard label="Båndbredde" value={formatBitrate(bandwidth) || "0 Mbit/s"} detail={bandwidthDetail} icon={<Gauge className="size-4" />} />
        <MetricCard label={`Afspilninger (${windowLabels[days]})`} value={String(history.length)} detail={playsDetail} icon={<Activity className="size-4" />} />
        <MetricCard label="Personer" value={String(namedPeople.length)} detail={viewersDetail} icon={<Users className="size-4" />} />
      </div>

      {sharingAlerts.length > 0 ? (
        <Card>
          <CardHeader
            title="Mulig deling af en personlig adresse"
            description="Vi stopper ikke afspilningen. Se om det stemmer, og lav en ny adresse, hvis den er kommet videre end beregnet."
          />
          <ul aria-label="Mulig deling" className="divide-y divide-line">
            {sharingAlerts.map((alert) => (
              <li key={alert.viewer_id || `${alert.profile}:${alert.viewer}`} className="flex flex-wrap items-start justify-between gap-4 px-5 py-4">
                <div className="flex min-w-0 flex-1 items-start gap-3">
                  <span aria-hidden className="mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-xl bg-warn-soft text-warn">
                    <ShieldAlert className="size-4" />
                  </span>
                  <div className="min-w-0">
                    <div className="font-medium">
                      {alert.viewer} har afspillet fra to forskellige internetadresser på samme tid.
                    </div>
                    <div className="mt-0.5 text-sm text-text-2">
                      Det kan være en telefon og en enhed derhjemme, eller en adresse der er delt med andre.
                      {alert.titles && alert.titles.length > 0 ? ` Det gjaldt ${alert.titles.join(", ")}.` : ""}
                    </div>
                  </div>
                </div>
                <Button variant="secondary" busy={rotate.isPending && rotate.variables === alert.viewer} disabled={rotate.isPending} onClick={() => rotate.mutate(alert.viewer)}>
                  <RefreshCw aria-hidden className="size-4" />
                  Lav ny adresse
                </Button>
              </li>
            ))}
          </ul>
        </Card>
      ) : null}

      <section aria-label="Ser lige nu">
        <div className="mb-3 flex items-center justify-between gap-3">
          <h2 className="flex items-center gap-2 text-lg font-semibold">
            {live.length > 0 ? (
              <span aria-hidden className="relative flex size-2.5">
                <span className="absolute inline-flex size-full animate-ping rounded-full bg-good opacity-60" />
                <span className="relative inline-flex size-2.5 rounded-full bg-good" />
              </span>
            ) : null}
            Ser lige nu
          </h2>
          {live.length > 0 ? <span className="text-xs text-text-3">Opdaterer automatisk hvert {Math.round(playbackPollInterval(live.length, "section") / 1000)}. sekund</span> : null}
        </div>
        {live.length === 0 ? (
          <Card>
            <Empty title="Ingen ser noget lige nu" icon={<Tv className="size-8" />}>
              Når nogen afspiller en film eller et afsnit i Stremio eller Nuvio, vises det her med det samme.
            </Empty>
          </Card>
        ) : (
          <div className="grid gap-4 md:grid-cols-2">
            {live.map((session) => <LiveSessionCard key={session.id} session={session} onStop={() => setStopping(session)} />)}
          </div>
        )}
      </section>

      <PlaybackStats history={history} days={Number(days)} windowLabel={windowLabels[days]} />

      <Dialog
        open={newAddress !== null}
        onClose={() => setNewAddress(null)}
        title={newAddress ? `Ny adresse til ${newAddress.name}` : "Ny adresse"}
        footer={<Button variant="primary" onClick={() => setNewAddress(null)}>Luk</Button>}
      >
        {newAddress ? (
          <div className="space-y-3">
            <p>Den gamle adresse holder op med at virke med det samme. {newAddress.name} beholder sine indstillinger, Min liste og historik, men den nye adresse skal installeres på personens enheder.</p>
            <label className="block text-sm font-medium" htmlFor="playback-new-address">Ny personlig adresse</label>
            <input id="playback-new-address" readOnly value={newAddress.manifest_url} onFocus={(event) => event.currentTarget.select()} className="w-full rounded-lg border border-line bg-surface-2 px-3 py-2 font-mono text-xs" />
            <Button
              variant="secondary"
              onClick={() => {
                void navigator.clipboard.writeText(newAddress.manifest_url)
                  .then(() => toast("good", "Adressen er kopieret."))
                  .catch(() => toast("bad", "Browseren tillod ikke kopiering. Markér adressen og kopiér den selv."))
              }}
            >Kopiér adressen</Button>
          </div>
        ) : null}
      </Dialog>

      {people.length > 0 ? (
        <Card>
          <CardHeader
            title="Hvem har set hvad"
            description={`Hver person med det, de har set de sidste ${windowLabels[days]}, nyeste først. Tryk på en person for kun at vise deres afspilninger nedenfor.`}
            action={person ? <Button variant="ghost" onClick={() => setPerson("")} className="h-8 px-2.5 text-xs">Vis alle</Button> : null}
          />
          <div className="grid items-start gap-3 p-4 md:grid-cols-2 xl:grid-cols-3" role="group" aria-label="Hvem har set hvad">
            {people.map((entry) => (
              <PersonWatchCard key={entry.viewerKey} person={entry} selected={person === entry.viewerKey} onSelect={() => setPerson(person === entry.viewerKey ? "" : entry.viewerKey)} />
            ))}
          </div>
        </Card>
      ) : null}

      {shared.liveCount + shared.historyCount > 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-line bg-surface px-4 py-3 text-sm shadow-card">
          <div className="flex min-w-0 flex-1 items-start gap-3">
            <span aria-hidden className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-xl bg-warn-soft text-warn">
              <Link2Off className="size-4" />
            </span>
            <div className="min-w-0">
              <div className="font-medium">
                {shared.liveCount > 0
                  ? `${shared.liveCount === 1 ? "1 aktiv afspilning bruger" : `${shared.liveCount} aktive afspilninger bruger`} stadig det gamle fælles link`
                  : `${shared.historyCount} tidligere ${shared.historyCount === 1 ? "afspilning" : "afspilninger"} fra det gamle fælles link`}
              </div>
              <div className="mt-0.5 text-xs text-text-2">
                {shared.addresses.length > 0 ? `Set fra IP: ${shared.addresses.join(", ")}. ` : ""}
                Når alle enheder har fået deres personlige adresse under{" "}
                <Link to="/indstillinger/stremio" className="font-medium text-accent-strong hover:underline">Indstillinger → Stremio og Nuvio</Link>,
                kan du slå fælles link fra og rydde gamle fælles-link poster her.
              </div>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {shared.labels.map((item) => (
              <Button
                key={item.label}
                variant={person === item.label ? "primary" : "secondary"}
                className="h-8 px-3 text-xs"
                onClick={() => setPerson(person === item.label ? "" : item.label)}
              >
                {item.label} ({item.count})
              </Button>
            ))}
            {shared.historyCount > 0 ? (
              <Button variant="ghost" className="h-8 px-3 text-xs text-bad hover:text-bad" onClick={() => setConfirmClearShared(true)}>
                <Trash2 aria-hidden className="size-3.5" />
                Ryd fælles-link historik
              </Button>
            ) : null}
          </div>
        </div>
      ) : null}

      <Card>
        <CardHeader
          title="Seneste afspilninger"
          description={person ? `Viser afspilninger for ${personLabel}.` : "Afsluttede afspilninger, nyeste først."}
          action={(
            <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
              {person ? (
                <button
                  type="button"
                  aria-label="Fjern personfilter"
                  onClick={() => setPerson("")}
                  className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-accent/30 bg-accent-soft px-2.5 text-xs font-medium text-accent-strong hover:bg-accent-soft/80"
                >
                  {personLabel}
                  <X aria-hidden className="size-3.5" />
                </button>
              ) : null}
              <SearchField value={search} onChange={setSearch} placeholder="Søg efter titel eller person…" label="Søg i afspilninger" />
            </div>
          )}
        />
        {filtered.length === 0 ? (
          <Empty title={history.length === 0 ? "Ingen afspilninger endnu" : "Ingen afspilninger matcher filteret"}>
            {history.length > 0 && (person || search) ? "Prøv at nulstille søgningen eller person-filteret." : undefined}
          </Empty>
        ) : (
          <ul aria-label="Seneste afspilninger" className="divide-y divide-line">
            {shown.map((session) => {
              const viewer = viewerLabel(session)
              const sharedRow = isSharedLinkSession(session)
              const pct = progressPercent(session)
              const ep = episodeLabel(session)
              return (
                <li key={session.id + session.started_at} className="flex items-center gap-3.5 px-5 py-3 transition-colors hover:bg-surface-2/50">
                  <Poster session={session} className="h-14 w-10 shrink-0" />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className={cx("line-clamp-2 break-words font-medium", !session.title && "text-text-3")}>{session.title || "Ukendt titel"}</span>
                      {ep ? <span className="shrink-0 rounded-md bg-surface-2 px-1.5 py-0.5 text-xs font-medium text-text-2">{ep}</span> : null}
                    </div>
                    <div className="mt-0.5 truncate text-xs text-text-3">
                      <span className="sm:hidden">{viewer} · </span>
                      {[session.quality, session.source, session.device].filter(Boolean).join(" · ")}
                    </div>
                    {session.failure_code ? (
                      <p className="mt-1 text-xs leading-snug text-warn">{playbackFailureExplanation(session.failure_code)}</p>
                    ) : null}
                    {pct > 0 ? (
                      <div className="mt-1.5 flex max-w-44 items-center gap-2">
                        <div className="h-1 flex-1 overflow-hidden rounded-full bg-surface-3">
                          <div className="h-full rounded-full bg-accent/80" style={{ width: `${pct}%` }} />
                        </div>
                        <span className="tabular text-[11px] text-text-3">{Math.round(pct)} %</span>
                      </div>
                    ) : null}
                  </div>
                  <div className="hidden items-center gap-2 sm:flex">
                    <ViewerAvatar name={viewer} shared={sharedRow} className="size-6 text-[10px]" />
                    <span className={cx("w-40 truncate text-sm", sharedRow ? "text-text-2" : "font-medium")}>{viewer}</span>
                  </div>
                  <div className="w-24 shrink-0 text-right text-sm sm:w-32">
                    <div className="font-medium" title={formatDateTime(session.started_at)}>{formatRelative(session.started_at)}</div>
                    <div className="tabular text-xs text-text-3">{formatPlayTime(sessionLength(session))}</div>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
        <ShowMore remaining={remaining} onClick={showMore} />
      </Card>

      <Dialog
        open={!!stopping}
        onClose={() => { if (!stop.isPending) setStopping(null) }}
        title="Afslut stream?"
        footer={(
          <>
            <Button variant="ghost" disabled={stop.isPending} onClick={() => setStopping(null)}>Fortryd</Button>
            <Button variant="danger" busy={stop.isPending} onClick={() => { if (stopping) stop.mutate(stopping.id) }}>Afslut stream</Button>
          </>
        )}
      >
        {stopping ? `Du stopper “${stopping.title || "Ukendt titel"}” for ${viewerLabel(stopping)}. Samme stream kan startes igen om to minutter.` : null}
        {stop.error ? <div role="alert" className="mt-3 rounded-xl border border-bad/25 bg-bad-soft p-3 text-[13px] text-bad">{errorMessage(stop.error)}</div> : null}
      </Dialog>
      <Dialog
        open={confirmClearShared}
        onClose={() => { if (!clearShared.isPending) setConfirmClearShared(false) }}
        title="Ryd fælles-link historik"
        footer={(
          <>
            <Button variant="ghost" disabled={clearShared.isPending} onClick={() => setConfirmClearShared(false)}>Fortryd</Button>
            <Button variant="danger" busy={clearShared.isPending} onClick={() => clearShared.mutate()}>Ryd fælles-link poster</Button>
          </>
        )}
      >
        Dette fjerner alle gemte afsluttede afspilninger via det gamle fælles link på tværs af alle perioder (heraf {shared.historyCount} i den valgte periode). Alle personers egne afspilninger beholdes.
        {clearShared.error ? <div role="alert" className="mt-3 rounded-xl border border-bad/25 bg-bad-soft p-3 text-[13px] text-bad">{errorMessage(clearShared.error)}</div> : null}
      </Dialog>
    </div>
  )
}

/** On the overview: who watches right now; hidden when nobody does. */
export function NowPlayingCard() {
  const query = useQuery({
    queryKey: ["playback", "live"],
    queryFn: ({ signal }) => loadLivePlayback(signal),
    refetchInterval: (state) => playbackPollInterval(state.state.data?.live.length ?? 0, "card"),
    refetchIntervalInBackground: false,
  })
  const live = query.data?.live ?? []
  if (query.error && !query.data) {
    return (
      <Card>
        <CardHeader
          title="Live afspilning"
          description="I Stremio og Nuvio."
          action={<Link to="/afspilning" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Afspilning</Link>}
        />
        <div className="p-4 sm:p-5"><ErrorBox error={query.error} retry={() => query.refetch()} /></div>
      </Card>
    )
  }
  if (live.length === 0) return null
  return (
    <Card>
      <CardHeader
        title={live.length === 1 ? "1 ser lige nu" : `${live.length} ser lige nu`}
        description="I Stremio og Nuvio."
        action={<Link to="/afspilning" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Afspilning</Link>}
      />
      <ul className="divide-y divide-line">
        {live.slice(0, 4).map((session) => {
          const viewer = viewerLabel(session)
          return (
            <li key={session.id}>
              <Link to="/afspilning" className="flex items-center gap-3.5 px-4 py-3 transition-colors hover:bg-surface-2/50 sm:px-5">
                <Poster session={session} className="h-16 w-11 shrink-0" />
                <div className="min-w-0 flex-1">
                  <div className="flex items-start justify-between gap-2">
                    <span className="line-clamp-2 break-words text-sm font-semibold">{session.title}{episodeLabel(session) ? ` · ${episodeLabel(session)}` : ""}</span>
                    <Badge tone={session.state === "playing" ? "good" : "neutral"} className="shrink-0">
                      {session.state === "playing" ? "Spiller" : "Ingen data"}
                    </Badge>
                  </div>
                  <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs text-text-2">
                    <ViewerAvatar name={viewer} shared={isSharedLinkSession(session)} className="size-4 text-[8px]" />
                    <span className="min-w-0 break-words">{viewer}</span>
                    {session.state === "playing" && session.bits_per_second > 0 ? <span className="shrink-0 text-text-3">· {formatBitrate(session.bits_per_second)}</span> : null}
                  </div>
                  <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-surface-3">
                    <div className={cx("h-full rounded-full", session.state === "playing" ? "bg-accent" : "bg-text-3")} style={{ width: `${progressPercent(session)}%` }} />
                  </div>
                </div>
              </Link>
            </li>
          )
        })}
      </ul>
    </Card>
  )
}
