import { useQuery } from "@tanstack/react-query"
import { CheckCircle2, ChevronDown, ChevronRight, Plus, SearchCheck } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import { loadAttentionWorkflows, loadCalendar, loadDashboard, loadRecentAdditions, loadSetupStatus, loadSystemHealth, type APIWorkflow } from "@/api/client"
import { Poster, sizedArtwork } from "@/components/poster"
import { OverviewHero } from "@/components/overview-hero"
import { Badge, Card, CardHeader, Dot, Empty, ErrorBox, ListSkeleton, PageHeader, Skeleton } from "@/components/ui"
import { formatDateTime, formatNumber, formatRelative, formatWeekday } from "@/format"
import { attentionLabel, stateLabel, stateTone, workflowDisplayState } from "@/i18n"
import { plexAltMountSummary } from "@/lib/altmount-status"
import { describeVariant, titleHref, workflowHref } from "@/lib/links"
import { greeting } from "@/lib/overview-tiles"
import { OwnerNotices } from "@/components/owner-notices"
import { NowPlayingCard } from "@/components/playback"
import { StreamingOverview } from "@/components/streaming-overview"
import { StreamingSummaryCard } from "@/components/streaming-summary"
import { WeeklySummaryCard } from "@/components/weekly-summary"
import { WhatsNewCard } from "@/components/whats-new"
import { usePlexModule } from "@/lib/modules"
import { displaySetupSteps } from "@/lib/setup"

export function OverviewPage() {
  const plex = usePlexModule()
  return plex ? <LibraryOverview /> : <StreamingOverview />
}

function LibraryOverview() {
  const dashboard = useQuery({ queryKey: ["dashboard"], queryFn: ({ signal }) => loadDashboard(signal), refetchInterval: 60_000 })
  const counts = dashboard.data?.counts
  const paused = dashboard.data?.background_tasks_enabled === false
  return (
    <>
      <PageHeader
        title="Oversigt"
        eyebrow={greeting(new Date())}
        description={counts ? summary(counts.needs_attention, counts.active_workflows, paused) : "Hvad der sker i dit bibliotek lige nu, og hvad der kræver dig."}
        actions={(
          <>
            <Link to="/bibliotek/mangler" className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-line bg-surface px-3.5 text-sm font-medium hover:bg-surface-2"><SearchCheck aria-hidden className="size-4" />Find manglende</Link>
            <Link to="/tilfoej" className="inline-flex min-h-10 items-center gap-2 rounded-lg bg-text px-3.5 text-sm font-semibold text-bg hover:opacity-90"><Plus aria-hidden className="size-4" />Tilføj titel</Link>
          </>
        )}
      />
      {dashboard.error ? <ErrorBox error={dashboard.error} retry={() => dashboard.refetch()} /> : null}
      <OwnerNotices />
      <SetupBanner />
      <WhatsNewCard />
      <OverviewHero counts={counts} paused={paused} />
      <NowPlayingCard />
      <StreamingSummaryCard />
      <WeeklySummaryCard />
      <RecentlyAdded />
      <div className="mt-6 grid gap-6 xl:grid-cols-[1.4fr_1fr]">
        <div className="flex min-w-0 flex-col gap-6">
          <AttentionPreview />
          <RecentWork workflows={dashboard.data?.recent_workflows} loading={dashboard.isPending} />
        </div>
        <div className="flex min-w-0 flex-col gap-6">
          <HealthCard />
          <UpcomingCard />
        </div>
      </div>
    </>
  )
}

function summary(attention: number, active: number, paused: boolean): string {
  const waiting = attention === 0 ? "Intet venter på dig." : attention === 1 ? "1 sag venter på dig." : `${formatNumber(attention)} sager venter på dig.`
  if (paused) return `${waiting} Baggrundsarbejdet er slået fra. Du kan stadig afspille film og serier.`
  return `${waiting} ${formatNumber(active)} åbne forløb i alt.`
}

/** Shown only while a required setup step is missing. */
function SetupBanner() {
  const query = useQuery({ queryKey: ["setup", "status"], queryFn: ({ signal }) => loadSetupStatus(signal) })
  if (!query.data || query.data.complete) return null
  const required = displaySetupSteps(query.data.steps).filter((step) => !step.optional)
  return (
    <Link to="/kom-i-gang" className="mb-6 flex items-center gap-3 rounded-xl border border-info/30 bg-info-soft p-4 text-sm hover:bg-surface-2">
      <div className="min-w-0 flex-1">
        <div className="font-medium">Opsætningen er ikke færdig</div>
        <div className="text-text-2">{required.filter((step) => step.done).length} af {required.length} trin er klaret. Se, hvad der mangler.</div>
      </div>
      <ChevronRight aria-hidden className="size-4 shrink-0" />
    </Link>
  )
}

/** The titles that most recently got a verified file in the library. */
function RecentlyAdded() {
  const query = useQuery({ queryKey: ["media", "recent"], queryFn: ({ signal }) => loadRecentAdditions(signal), refetchInterval: 60_000 })
  const items = query.data ?? []
  return (
    <Card className="mt-6">
      <CardHeader title="Senest tilføjet" description="De nyeste film og afsnit, der er hentet, kontrolleret og lagt i biblioteket." action={<Link to="/bibliotek?sort=senest-tilfoejet" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Se alle</Link>} />
      {query.error ? <div className="p-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {query.isPending ? <div className="flex gap-3.5 overflow-hidden px-5 py-4">{Array.from({ length: 4 }, (_, index) => <Skeleton key={index} className="aspect-video w-60 shrink-0 rounded-xl" />)}</div> : null}
      {!query.isPending && !query.error && items.length === 0 ? <Empty title="Intet er hentet endnu">Når en film eller et afsnit er lagt i biblioteket, vises det her.</Empty> : null}
      {items.length > 0 ? (
        <ul aria-label="Senest tilføjet" className="flex snap-x snap-mandatory gap-3.5 overflow-x-auto px-5 py-4">
          {items.map((item) => {
            const wide = sizedArtwork(item.backdrop_url, "w780")
            const poster = sizedArtwork(item.poster_url, "w185")
            return (
              <li key={item.media_id} className="w-60 shrink-0 snap-start">
                <Link to={titleHref(item.media_id)} className="group block">
                  <div className="relative aspect-video w-full overflow-hidden rounded-xl bg-surface-3 shadow-card ring-1 ring-line/60">
                    {wide ? (
                      <img src={wide} alt="" loading="lazy" className="size-full object-cover transition-transform duration-300 group-hover:scale-[1.03]" />
                    ) : poster ? (
                      <>
                        <img src={poster} alt="" aria-hidden loading="lazy" className="size-full scale-110 object-cover opacity-35 blur-md" />
                        <div className="absolute inset-0 flex items-center justify-center p-2">
                          <img src={poster} alt="" loading="lazy" className="h-full rounded-md object-contain shadow-md transition-transform duration-300 group-hover:scale-[1.04]" />
                        </div>
                      </>
                    ) : (
                      <div className="flex size-full items-center justify-center p-4 text-center text-xs font-medium text-text-2">{item.title}</div>
                    )}
                  </div>
                  <div className="mt-2 truncate text-sm font-semibold group-hover:underline">{item.title}</div>
                  <div className="truncate text-xs text-text-2">{describeVariant(item)} · {formatRelative(item.added_at)}</div>
                </Link>
              </li>
            )
          })}
        </ul>
      ) : null}
    </Card>
  )
}

function AttentionPreview() {
  const query = useQuery({ queryKey: ["workflows", "attention"], queryFn: ({ signal }) => loadAttentionWorkflows(signal), refetchInterval: 60_000 })
  const items = query.data ?? []
  return (
    <Card>
      <CardHeader
        title="Kræver handling"
        description="Arbejde der er gået i stå og venter på en beslutning fra dig."
        action={items.length > 0 ? <Link to="/handling" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Se alle</Link> : null}
      />
      {query.error ? <div className="p-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {query.isPending ? <ListSkeleton /> : null}
      {!query.isPending && items.length === 0 && !query.error ? (
        <Empty title="Alt kører af sig selv" icon={<CheckCircle2 aria-hidden className="size-8 text-good" />}>Intet venter på dig lige nu.</Empty>
      ) : null}
      <ul className="divide-y divide-line">
        {items.slice(0, 6).map((workflow) => (
          <li key={workflow.id}>
            <Link to={workflowHref(workflow)} className="flex items-center gap-3 px-5 py-3 hover:bg-surface-2">
              <Dot tone="warn" />
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">{workflow.title}{workflow.year ? <span className="font-normal text-text-3"> ({workflow.year})</span> : null}</div>
                <div className="truncate text-sm text-text-2">{describeVariant(workflow)} · {attentionLabel(workflow.attention_code) || stateLabel(workflow.state)}</div>
              </div>
              <ChevronRight aria-hidden className="size-4 shrink-0 text-text-3" />
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function RecentWork({ workflows, loading }: { workflows?: APIWorkflow[]; loading: boolean }) {
  return (
    <Card>
      <CardHeader title="Senest ændret" description="De nyeste skridt i dit arbejde." action={<Link to="/arbejde" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Alt arbejde</Link>} />
      {loading ? <ListSkeleton /> : null}
      {!loading && workflows && workflows.length === 0 ? <Empty title="Intet arbejde endnu">Tilføj en film eller serie, så begynder Media Manager.</Empty> : null}
      <ul className="divide-y divide-line">
        {(workflows ?? []).slice(0, 8).map((workflow) => (
          <li key={workflow.id}>
            <Link to={workflowHref(workflow)} className="flex items-center gap-3 px-5 py-3 hover:bg-surface-2">
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">{workflow.title}</div>
                <div className="truncate text-sm text-text-2">{describeVariant(workflow)} · {formatRelative(workflow.updated_at)}</div>
              </div>
              <Badge tone={stateTone(workflowDisplayState(workflow))}>{stateLabel(workflowDisplayState(workflow))}</Badge>
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function HealthCard() {
  const query = useQuery({ queryKey: ["health"], queryFn: ({ signal }) => loadSystemHealth(signal), refetchInterval: 60_000 })
  const [expanded, setExpanded] = useState(false)
  const health = query.data
  const failing = (health?.components ?? []).filter((component) => component.enabled && component.consecutive_failure > 0)
  const mountsDown = (health?.mounts ?? []).filter((mount) => mount.state !== "available")
  const databaseOk = health ? health.database_state === "ready" && health.schema_version === health.expected_schema : undefined
  const plexView = plexAltMountSummary(health?.plex_altmount)
  const allOk = Boolean(health && databaseOk && mountsDown.length === 0 && (!plexView || plexView.ok) && failing.length === 0 && health.outbox.retrying === 0)
  const showRows = !allOk || expanded
  return (
    <Card>
      <CardHeader title="Systemstatus" action={<Link to="/system" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Detaljer</Link>} />
      <div className="space-y-3 px-5 py-4 text-sm">
        {query.error ? <ErrorBox error={query.error} /> : null}
        {!health && !query.error ? <Skeleton className="h-20" /> : null}
        {health && allOk ? (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2.5">
              <CheckCircle2 aria-hidden className="size-4 shrink-0 text-good" />
              <span className="font-medium">Alt fungerer normalt</span>
            </div>
            <button
              type="button"
              onClick={() => setExpanded((value) => !value)}
              aria-expanded={expanded}
              className="inline-flex min-h-10 items-center gap-1 rounded-md px-1.5 text-xs font-medium text-text-2 hover:bg-surface-2 hover:text-text"
            >
              {expanded ? "Skjul detaljer" : "Vis tekniske detaljer"}
              <ChevronDown aria-hidden className={`size-3.5 transition-transform ${expanded ? "rotate-180" : ""}`} />
            </button>
          </div>
        ) : null}
        {health && showRows ? (
          <div className={allOk ? "space-y-2.5 border-t border-line pt-3" : "space-y-3"}>
            <HealthRow ok={databaseOk ?? false} label="Database" detail={databaseOk ? `Klar · ${health.database_latency_ms} ms` : `Skema ${health.schema_version} af ${health.expected_schema}`} />
            <HealthRow ok={mountsDown.length === 0} label="AltMount-drev" detail={mountsDown.length === 0 ? `${health.mounts?.length ?? 0} ${(health.mounts?.length ?? 0) === 1 ? "tilgængeligt" : "tilgængelige"}` : mountsDown.map((mount) => mount.name).join(", ") + (mountsDown.length === 1 ? " er utilgængeligt" : " er utilgængelige")} />
            {plexView ? <HealthRow ok={plexView.ok} label="Plex ser AltMount" detail={plexView.detail} /> : null}
            <HealthRow ok={failing.length === 0} label="Forbindelser" detail={failing.length === 0 ? "Ingen fejl" : failing.map((component) => component.name).join(", ")} />
            <HealthRow ok={health.outbox.retrying === 0} label="Baggrundskø" detail={`${formatNumber(health.outbox.due)} klar · ${formatNumber(health.outbox.retrying)} prøver igen`} />
          </div>
        ) : null}
        {health ? <div className="pt-0.5 text-xs text-text-3">Tjekket {formatDateTime(health.checked_at)}</div> : null}
      </div>
    </Card>
  )
}

function HealthRow({ ok, label, detail }: { ok: boolean; label: string; detail: string }) {
  return (
    <div className="flex items-center gap-3">
      <Dot tone={ok ? "good" : "warn"} />
      <span className="w-32 shrink-0 font-medium">{label}</span>
      <span className="min-w-0 flex-1 truncate text-text-2">{detail}</span>
    </div>
  )
}

function localDateKey(date: Date): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`
}

function UpcomingCard() {
  const query = useQuery({ queryKey: ["calendar"], queryFn: ({ signal }) => loadCalendar(signal) })
  const today = new Date()
  const todayKey = localDateKey(today)
  const weekEnd = new Date(today.getFullYear(), today.getMonth(), today.getDate() + 7)
  const weekKey = localDateKey(weekEnd)
  const upcoming = (query.data ?? []).filter((entry) => {
    const day = entry.air_date.slice(0, 10)
    return day >= todayKey && day < weekKey
  })
  return (
    <Card>
      <CardHeader title="Den næste uge" description="Nye afsnit, som Media Manager holder øje med." action={<Link to="/kalender" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Kalender</Link>} />
      {query.isPending ? <ListSkeleton /> : null}
      {query.error ? <div className="p-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {!query.isPending && !query.error && upcoming.length === 0 ? <Empty title="Ingen nye afsnit i den kommende uge" /> : null}
      <ul className="divide-y divide-line">
        {upcoming.slice(0, 8).map((entry) => (
          <li key={`${entry.workflow_id}-${entry.season}-${entry.episode}`}>
            <Link to={titleHref(entry.media_id)} className="flex items-center gap-3 px-5 py-3 hover:bg-surface-2">
              <Poster compact src={sizedArtwork(entry.poster_url, "w185")} title={entry.media_title} kind={entry.media_kind} className="w-9 shrink-0 rounded-md" />
              <div className="min-w-0 flex-1">
                <div className="truncate font-medium">{entry.media_title}</div>
                <div className="truncate text-sm text-text-2">S{String(entry.season).padStart(2, "0")}E{String(entry.episode).padStart(2, "0")}{entry.episode_title ? ` · ${entry.episode_title}` : ""}</div>
              </div>
              <span className="shrink-0 text-sm text-text-2">{formatWeekday(entry.air_date)}</span>
              <ChevronRight aria-hidden className="size-4 shrink-0 text-text-3" />
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  )
}


