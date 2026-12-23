import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { CircleAlert, CircleCheck, ChevronRight, DatabaseBackup, HeartPulse } from "lucide-react"
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import {
  loadBackgroundLanes, loadBackups, loadCatalogs, loadDashboard, loadIndexers, loadNuvioSync, loadSetupStatus, loadStaleOutbox, loadSystemHealth,
  retireStaleOutbox, type APIBackupRecord, type APIIndexerUsage, type APIStaleOutboxSummary,
} from "@/api/client"
import { NuvioProfilesCard } from "@/components/nuvio-profiles"
import { BackgroundLanesCard } from "@/components/tasks-section"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader, Dialog, Dot, ErrorBox, ListSkeleton, PageHeader } from "@/components/ui"
import { formatDateTime, formatNumber, formatRelative, pluralize } from "@/format"
import { backupTooOld, confirmedExternalCopy } from "@/lib/backup-evidence"
import { catalogLabel, errorMessage } from "@/i18n"
import { altMountSilent, openSetupSteps, setupIssues } from "@/lib/setup"
import { taskName } from "@/lib/tasks"

function usableBackup(record: APIBackupRecord): boolean {
  return record.state === "verified" && Boolean(record.filename) && (!record.local_file_deleted || confirmedExternalCopy(record))
}

function latestVerified(records: APIBackupRecord[]): APIBackupRecord | undefined {
  return records
    .filter(usableBackup)
    .sort((a, b) => Date.parse(b.completed_at ?? b.created_at) - Date.parse(a.completed_at ?? a.created_at))[0]
}

function indexerTone(indexer: APIIndexerUsage): "good" | "warn" | "bad" | "neutral" {
  if (!indexer.enabled) return indexer.pacing.last_outcome === "rate_limited" ? "warn" : "neutral"
  if (!indexer.commissioned) return "warn"
  const budget = indexer.effective_budget
  if (budget?.queries.blocked || budget?.grabs.blocked || budget?.background_queries.blocked) return "warn"
  if (indexer.pacing.consecutive_failures > 0 || indexer.pacing.last_outcome === "rate_limited") return "bad"
  return "good"
}

function indexerLine(indexer: APIIndexerUsage): string {
  if (!indexer.enabled) {
    return indexer.pacing.last_outcome === "rate_limited"
      ? "Slået fra – udbyderen svarer, at grænsen er nået. Der skal ny nøgle eller ny kvote til."
      : "Slået fra"
  }
  if (!indexer.commissioned) return "Ikke godkendt endnu"
  const budget = indexer.effective_budget
  if (budget?.queries.blocked) return "Grænsen for søgninger er nået"
  if (budget?.grabs.blocked) return "Grænsen for hentninger er nået"
  if (budget?.background_queries.blocked) return "Grænsen for baggrundssøgninger er nået"
  if (indexer.pacing.last_outcome === "rate_limited") return "Udbyderen afviser lige nu på grund af kvote"
  if (indexer.pacing.consecutive_failures > 0) return `${formatNumber(indexer.pacing.consecutive_failures)} fejl i træk`
  return indexer.pacing.last_outcome === "no_results" ? "OK – ingen resultater sidst" : "OK"
}

function nuvioSummary(summary?: string): { needsUpdate: number; problems: number } {
  const updates = /skal opdateres:\s*(\d+)/i.exec(summary ?? "")
  const problems = /problemer:\s*(\d+)/i.exec(summary ?? "")
  return { needsUpdate: updates ? Number(updates[1]) : 0, problems: problems ? Number(problems[1]) : 0 }
}

/** A plain-Danish overview of what is running and what needs the owner. */
export function StatusPage() {
  const health = useQuery({ queryKey: ["health"], queryFn: ({ signal }) => loadSystemHealth(signal), refetchInterval: 30_000 })
  const backups = useQuery({ queryKey: ["backups"], queryFn: ({ signal }) => loadBackups(signal), refetchInterval: 60_000 })
  const indexers = useQuery({ queryKey: ["indexers"], queryFn: ({ signal }) => loadIndexers(signal), refetchInterval: 60_000 })
  const nuvio = useQuery({ queryKey: ["nuvio-profiles"], queryFn: ({ signal }) => loadNuvioSync(signal), refetchInterval: (query) => query.state.data?.pending ? 3_000 : 60_000 })
  const dashboard = useQuery({ queryKey: ["dashboard"], queryFn: ({ signal }) => loadDashboard(signal), refetchInterval: 60_000 })
  const stale = useQuery({ queryKey: ["stale-outbox"], queryFn: ({ signal }) => loadStaleOutbox(signal), refetchInterval: 60_000 })
  const lanes = useQuery({ queryKey: ["system-lanes"], queryFn: ({ signal }) => loadBackgroundLanes(signal), refetchInterval: 30_000 })

  const setup = useQuery({ queryKey: ["setup", "status"], queryFn: ({ signal }) => loadSetupStatus(signal), refetchInterval: 60_000 })
  const catalogs = useQuery({ queryKey: ["catalogs"], queryFn: ({ signal }) => loadCatalogs(signal), refetchInterval: 60_000 })

  const sources = [
    { name: "databasen", query: health },
    { name: "backup", query: backups },
    { name: "indexerne", query: indexers },
    { name: "Nuvio-profilerne", query: nuvio },
    { name: "baggrundsarbejdet", query: dashboard },
    { name: "de gamle hændelser", query: stale },
    { name: "streaming-banerne", query: lanes },
    { name: "opsætningen", query: setup },
    { name: "katalogerne", query: catalogs },
  ]
  const unread = sources.filter(({ query }) => query.error)
  const anyError = unread.length > 0
  const loading = sources.some(({ query }) => query.isPending)

  const issues: string[] = []
  const info: string[] = []
  if (health.data) {
    if (health.data.database_state !== "ready") issues.push("Databasen er ikke klar")
    if (health.data.schema_version !== health.data.expected_schema) issues.push(`Databasen har skema ${health.data.schema_version}, men forventer ${health.data.expected_schema}`)
  }
  const openSteps = openSetupSteps(setup.data?.steps ?? [])
  const unfinished = openSteps.some((step) => !altMountSilent(step))
  issues.push(...setupIssues(setup.data?.steps ?? []))
  for (const profile of catalogs.data ?? []) {
    // A missing TMDB key is a step of the setup.
    if (profile.outcome === "failed" && !profile.missing_tmdb && !profile.running) issues.push(`Kataloget til ${catalogLabel(profile.profile).toLocaleLowerCase("da")}en kunne ikke bygges sidst`)
  }
  if (indexers.data) {
    for (const indexer of indexers.data) {
      if (indexer.enabled && (!indexer.commissioned || indexer.effective_budget?.queries.blocked || indexer.effective_budget?.grabs.blocked || indexer.effective_budget?.background_queries.blocked || indexer.pacing.consecutive_failures > 0 || indexer.pacing.last_outcome === "rate_limited")) {
        issues.push(`${indexer.name}: ${indexerLine(indexer)}`)
      }
      if (!indexer.enabled && indexer.pacing.last_outcome === "rate_limited") {
        issues.push(`${indexer.name}: ${indexerLine(indexer)}`)
      }
    }
  }
  if (backups.data) {
    const latest = latestVerified(backups.data.records)
    if (!backups.data.configured) issues.push("Der bliver ikke taget backup, fordi serveren mangler en backup-nøgle")
    else if (!latest) issues.push("Der er ingen verificeret backup endnu")
    else if (backupTooOld(latest)) issues.push("Den nyeste backup er mere end 26 timer gammel")
  }
  if (nuvio.data?.available && nuvio.data.last) {
    const summary = nuvioSummary(nuvio.data.last.summary)
    if (!nuvio.data.last.ok) issues.push("Nuvio-profil-synkroniseringen fejlede sidst")
    else if (summary.needsUpdate > 0) issues.push(`${pluralize(summary.needsUpdate, "Nuvio-profil", "Nuvio-profiler")} trænger til opdatering`)
    if (nuvio.data.last.ok && summary.problems > 0) issues.push(`Nuvio-profil-synkroniseringen melder ${pluralize(summary.problems, "problem", "problemer")}`)
  }
  if (stale.data?.total) info.push(`${formatNumber(stale.data.total)} gamle hændelser fra den tidligere Plex-opsætning ligger stadig i køen.`)
  if (dashboard.data?.background_tasks_enabled === false) info.push("Baggrundsarbejdet for den gamle Plex-kø er slået fra; streaming-banerne kan styres nedenfor.")
  if (lanes.data?.some((lane) => lane.pausable && lane.paused)) issues.push("En eller flere streaming-baner i baggrunden er sat på pause")

  const tone = anyError ? "warn" : issues.length > 0 ? "warn" : loading ? "neutral" : "good"
  const title = anyError ? "Kan ikke vurdere alt lige nu" : loading ? "Tjekker systemet…" : issues.length > 0 ? "Der er noget, du skal se på" : "Alt kører"
  const subtitle = anyError
    ? [`Kunne ikke læse ${unread.length > 4 ? "de fleste oplysninger" : new Intl.ListFormat("da").format(unread.map(({ name }) => name))}`, ...issues].join(" · ")
    : loading
      ? "Henter status fra Media Manager."
      : issues.length > 0
        ? issues.join(" · ")
        : "Database, backup, indexere og streaming ser rigtige ud."

  return (
    <>
      <PageHeader title="Status" eyebrow="Drift" description="Et enkelt overblik over, om Media Manager, backup, indexere og streaming har det godt." />
      <div className="flex flex-col gap-6">
        <Card className={tone === "good" ? "border-good/40" : tone === "warn" ? "border-warn/40" : undefined}>
          <div className="flex items-start gap-3 p-5 sm:p-6">
            <span aria-hidden className={tone === "good" ? "text-good" : tone === "warn" ? "text-warn" : "text-text-3"}>
              {tone === "good" ? <CircleCheck className="size-6" /> : tone === "warn" ? <CircleAlert className="size-6" /> : <HeartPulse className="size-6" />}
            </span>
            <div className="min-w-0 flex-1">
              <div role="status" aria-live="polite">
                <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
                <p className="mt-1 text-sm leading-relaxed text-text-2">{subtitle}</p>
              </div>
              {anyError || openSteps.length > 0 ? (
                <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1">
                  {anyError ? <Button busy={unread.some(({ query }) => query.isFetching)} onClick={() => unread.forEach(({ query }) => void query.refetch())}>Prøv igen</Button> : null}
                  {openSteps.length > 0 ? (
                    <Link to={unfinished ? "/kom-i-gang" : "/indstillinger/usenet-servere"} className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">{unfinished ? "Åbn Kom i gang" : "Åbn Usenet-servere"}</Link>
                  ) : null}
                </div>
              ) : null}
              {info.length > 0 ? (
                <ul className="mt-3 space-y-1 text-sm text-text-2">
                  {info.map((line) => <li key={line} className="flex gap-2"><span aria-hidden>·</span><span>{line}</span></li>)}
                </ul>
              ) : null}
            </div>
          </div>
        </Card>

        <div className="grid min-w-0 gap-6 xl:grid-cols-2">
          <div className="flex min-w-0 flex-col gap-6">
            <BackupCard query={backups} />
            <IndexersCard query={indexers} />
            <OldQueueCard query={stale} />
          </div>
          <div className="flex min-w-0 flex-col gap-6">
            <NuvioArea query={nuvio} />
            <BackgroundLanesCard />
          </div>
        </div>
      </div>
    </>
  )
}

function NuvioArea({ query }: { query: { data?: { available: boolean }; error: unknown; isPending: boolean; refetch: () => unknown } }) {
  if (query.error) return <Card><CardHeader title="Nuvio-profiler" description="Kunne ikke læse synkroniseringen af Nuvio-profiler." /><div className="p-5"><ErrorBox error={query.error} retry={() => query.refetch()} /></div></Card>
  if (query.isPending) return <Card><CardHeader title="Nuvio-profiler" description="Tjekker synkroniseringen af Nuvio-profiler." /><ListSkeleton rows={3} /></Card>
  if (query.data?.available) return <NuvioProfilesCard />
  return (
    <Card>
      <CardHeader title="Nuvio-profiler" description="Synkroniseringen af Nuvio-profiler er ikke sat op på denne server." />
      <div className="px-5 pb-5 text-sm text-text-2">Media Manager viser stadig kataloger og afspilning; der er blot ingen lokal profil-synkronisering at holde øje med.</div>
    </Card>
  )
}

function QueryCard<T>({ title, description, query, children, action }: {
  title: string
  description: string
  query: { data?: T; error: unknown; isPending: boolean; refetch: () => unknown }
  children: (data: T) => ReactNode
  action?: ReactNode
}) {
  return (
    <Card>
      <CardHeader title={title} description={description} action={action} />
      {query.error ? <div className="p-5"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {query.isPending && !query.error ? <ListSkeleton rows={3} /> : null}
      {query.data ? <div className="px-5 pb-4 pt-2">{children(query.data)}</div> : null}
    </Card>
  )
}

function BackupCard({ query }: { query: { data?: { configured: boolean; records: APIBackupRecord[] }; error: unknown; isPending: boolean; refetch: () => unknown } }) {
  return (
    <QueryCard
      title="Backup"
      description="Den nyeste sikkerhedskopi, der er kontrolleret og kan gendannes."
      query={query}
      action={<Link to="/system/backup" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Se backup</Link>}
    >
      {(data) => {
        const latest = latestVerified(data.records)
        return (
          <div className="flex items-start gap-3 py-2 text-sm">
            <span aria-hidden className="mt-0.5 text-text-3"><DatabaseBackup className="size-4" /></span>
            <div className="min-w-0 flex-1">
              {latest ? (
                <>
                  <div className="font-medium">Seneste verificerede backup <span title={formatDateTime(latest.completed_at ?? latest.created_at)} className="font-normal text-text-2">· {formatRelative(latest.completed_at ?? latest.created_at)}</span></div>
                  <div className="mt-0.5 break-all text-xs text-text-3">{latest.filename ?? latest.id}</div>
                </>
              ) : <div className="font-medium text-warn">Ingen verificeret backup fundet endnu</div>}
              {!data.configured ? <div className="mt-1 text-xs text-warn">Backup er ikke sat op.</div> : null}
            </div>
          </div>
        )
      }}
    </QueryCard>
  )
}

function IndexersCard({ query }: { query: { data?: APIIndexerUsage[]; error: unknown; isPending: boolean; refetch: () => unknown } }) {
  return (
    <QueryCard
      title="Indexere"
      description="De tjenester, Media Manager søger i. Indexere, der er slået fra, vises med årsagen, så du ved, om der skal en ny nøgle til."
      query={query}
      action={<Link to="/kilder" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Se kilder</Link>}
    >
      {(items) => items.length === 0 ? (
        <p className="py-2 text-sm text-text-2">Ingen indexere endnu. Tilføj mindst én under Kilder, før Media Manager kan finde film og serier.</p>
      ) : (
        <ul className="divide-y divide-line">
          {[...items].sort((a, b) => Number(b.enabled) - Number(a.enabled) || a.name.localeCompare(b.name, "da")).map((indexer) => (
            <li key={indexer.id} className="flex items-start gap-3 py-3 text-sm">
              <span className="mt-2"><Dot tone={indexerTone(indexer)} /></span>
              <span className="min-w-0 flex-1">
                <span className="block font-medium">{indexer.name.replace(/\s*\{DK\}\s*/i, "")}</span>
                <span className="mt-0.5 block text-xs text-text-2">{indexerLine(indexer)}</span>
              </span>
              <Link to="/kilder" aria-label={`Åbn ${indexer.name} i Kilder`} className="inline-flex size-10 shrink-0 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text"><ChevronRight aria-hidden className="size-4" /></Link>
            </li>
          ))}
        </ul>
      )}
    </QueryCard>
  )
}

function OldQueueCard({ query }: { query: { data?: APIStaleOutboxSummary; error: unknown; isPending: boolean; refetch: () => unknown } }) {
  const toast = useToast()
  const client = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const cleanup = useMutation({
    mutationFn: (days: number) => retireStaleOutbox(days),
    onSuccess: async (result) => {
      setConfirming(false)
      toast("good", result.retired > 0 ? `${pluralize(result.retired, "gammel hændelse", "gamle hændelser")} er ryddet op.` : "Der var ingenting at rydde op.")
      await Promise.all([
        client.invalidateQueries({ queryKey: ["stale-outbox"] }),
        client.invalidateQueries({ queryKey: ["health"] }),
        client.invalidateQueries({ queryKey: ["dashboard"] }),
        client.invalidateQueries({ queryKey: ["system-tasks"] }),
      ])
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  return (
    <>
    <QueryCard
      title="Gamle Plex-hændelser"
      description="Rester efter den gamle Plex-opsætning. Oprydningen markerer gamle søge- og hente-hændelser som afsluttede, så de forlader køen; backup og aktive opgaver røres ikke, og rækkerne slettes ikke med det samme."
      query={query}
    >
      {(summary) => (
        <div className="space-y-3">
          {summary.total > 0 ? (
            <>
              <p className="text-sm">
                <strong className="tabular">{formatNumber(summary.total)}</strong> hændelser er ældre end {summary.older_than_days} dage
                {summary.oldest_at ? <> · ældste <span title={formatDateTime(summary.oldest_at)}>{formatRelative(summary.oldest_at)}</span></> : null}.
              </p>
              {summary.by_type.length > 0 ? (
                <ul className="space-y-1 text-xs text-text-2">
                  {summary.by_type.slice(0, 4).map((row) => (
                    <li key={row.event_type} className="flex justify-between gap-3"><span>{taskName(row.event_type)}</span><span className="tabular">{formatNumber(row.count)}</span></li>
                  ))}
                </ul>
              ) : null}
              <Button variant="danger" onClick={() => setConfirming(true)}>Ryd gamle hændelser op</Button>
            </>
          ) : <p className="text-sm text-text-2">Der ligger ingen gamle hændelser i køen. <Badge tone="good">Rent</Badge></p>}
        </div>
      )}
    </QueryCard>
    <Dialog
      open={confirming}
      onClose={() => { if (!cleanup.isPending) setConfirming(false) }}
      title="Ryd gamle Plex-hændelser?"
      footer={<>
        <Button variant="ghost" disabled={cleanup.isPending} onClick={() => setConfirming(false)}>Fortryd</Button>
        <Button variant="danger" busy={cleanup.isPending} onClick={() => query.data && cleanup.mutate(query.data.older_than_days)}>Ryd op</Button>
      </>}
    >
      <div className="space-y-3 text-sm">
        <p>Hændelser ældre end {query.data?.older_than_days ?? 30} dage markeres som afsluttede og forlader køen. De slettes ikke med det samme, og aktive opgaver bliver ikke rørt.</p>
        <p className="text-text-2">Det er især rester fra den gamle Plex-opsætning. Streaming, backup og afspilning påvirkes ikke.</p>
        {cleanup.error ? <p role="alert" className="text-sm text-bad">{errorMessage(cleanup.error)}</p> : null}
      </div>
    </Dialog>
    </>
  )
}
