import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useMemo, useState, type ReactNode } from "react"
import { ChevronRight, Download, HardDriveDownload, Inbox, Play, Radar, Trash2 } from "lucide-react"
import { Link, useParams } from "react-router"

import { backupDownloadHref, confirmRealFilePurge, createBackup, loadActivity, loadBackups, loadQueue, loadRecycle, loadRepairs, loadSupportBundle, loadSystemHealth, loadSystemInfo, restoreAdoptedFiles, restoreRecycle, retryBackupOffsite, type APIRecycleEntry } from "@/api/client"
import { AltMountStatusSection } from "@/components/altmount-status"
import { chipColor, IconChip, initials } from "@/components/icon-chip"
import { PlexAccessFix } from "@/components/plex-access"
import { QueueTimings } from "@/components/queue-timings"
import { useToast } from "@/components/toast"
import { Dialog, Badge, Button, Card, CardHeader, cx, Dot, Empty, ErrorBox, PageHeader, PillNav, ShowMore, ListSkeleton } from "@/components/ui"
import { HostSection, LogSection } from "@/components/ops-sections"
import { TasksSection } from "@/components/tasks-section"
import { formatBytes, formatDateTime, formatNumber, formatRelative, pluralize } from "@/format"
import { activityActorLabel, activityLabel, backupStateLabel, componentKindLabel, componentOutcomeLabel, errorMessage, externalCopyLabel, humanize, queueEventLabel, repairReasonLabel, translateDetail } from "@/i18n"
import { plexAltMountGuide, plexAltMountLine } from "@/lib/altmount-status"
import { backupDownloadable, backupScheduleText, confirmedExternalCopy, externalCopyState, latestExternalCopy, latestRestoreTest } from "@/lib/backup-evidence"
import { invalidateRecycleMutation } from "@/lib/cache"
import { scopeLabel, titleHref, workflowHref } from "@/lib/links"
import { useShowMore } from "@/lib/show-more"
import type { Tone } from "@/lib/tone"

const sections = [
  { id: "", label: "Status" },
  { id: "server", label: "Server" },
  { id: "log", label: "Log" },
  { id: "altmount", label: "AltMount" },
  { id: "koe", label: "Baggrundskø" },
  { id: "opgaver", label: "Opgaver" },
  { id: "backup", label: "Backup" },
  { id: "reparationer", label: "Reparationer" },
  { id: "papirkurv", label: "Papirkurv" },
  { id: "aktivitet", label: "Aktivitet" },
]

/** The coloured icon each kind of connection gets on the status page. */
const kindChip: Record<string, { color: string; icon: ReactNode }> = {
  altmount: { color: "#0d9488", icon: <HardDriveDownload className="size-4" /> },
  newznab: { color: "#2563eb", icon: <Radar className="size-4" /> },
  oldboys: { color: "#2563eb", icon: <Radar className="size-4" /> },
  plex: { color: "#d97706", icon: <Play className="size-4" /> },
  seerr: { color: "#7c3aed", icon: <Inbox className="size-4" /> },
}

export function SystemPage() {
  const { section = "" } = useParams()
  return (
    <>
      <PageHeader title="System" description="Hvordan Media Manager og forbindelserne har det." />
      <PillNav label="System" items={sections.map((entry) => ({ to: entry.id ? `/system/${entry.id}` : "/system", label: entry.label, end: true }))} />
      {section === "" ? <Status /> : null}
      {section === "server" ? <HostSection /> : null}
      {section === "log" ? <LogSection /> : null}
      {section === "altmount" ? <AltMountStatusSection /> : null}
      {section === "koe" ? <Queue /> : null}
      {section === "opgaver" ? <TasksSection /> : null}
      {section === "backup" ? <Backups /> : null}
      {section === "reparationer" ? <Repairs /> : null}
      {section === "papirkurv" ? <RecycleBin /> : null}
      {section === "aktivitet" ? <ActivityLog /> : null}
      {!sections.some((entry) => entry.id === section) ? <Card><Empty title="Ukendt systemside">Vælg en fane ovenfor.</Empty></Card> : null}
    </>
  )
}

function Status() {
  const health = useQuery({ queryKey: ["health"], queryFn: ({ signal }) => loadSystemHealth(signal), refetchInterval: 30_000 })
  const info = useQuery({ queryKey: ["system", "info"], queryFn: ({ signal }) => loadSystemInfo(signal) })
  if (health.error) return <ErrorBox error={health.error} retry={() => health.refetch()} />
  if (!health.data) return <Card><ListSkeleton /></Card>
  const h = health.data
  return (
    <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
      <Card>
        <CardHeader title="Forbindelser" description={`Tjekket ${formatDateTime(h.checked_at)}`} />
        <ul className="status-list divide-y divide-line">
          {[...h.components].sort((a, b) => a.kind.localeCompare(b.kind) || a.name.localeCompare(b.name, "da")).map((component) => {
            const tone = !component.enabled ? "neutral" : component.consecutive_failure > 0 ? "bad" : component.configuration_state === "awaiting_commission" ? "warn" : "good"
            const target = component.kind === "newznab" || component.kind === "oldboys" ? "/kilder" : "/indstillinger/forbindelser"
            return (
              <li key={component.id}>
                <Link to={target} className="flex items-center gap-3 px-5 py-3 text-sm transition-colors hover:bg-surface-2">
                  <IconChip color={kindChip[component.kind]?.color ?? chipColor(component.name)} className="size-8 rounded-lg">{kindChip[component.kind]?.icon ?? initials(component.name)}</IconChip>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{component.name.replace(/\s*\{DK\}\s*/i, "")}</span>
                    <span className="block text-xs text-text-3">{componentKindLabel(component.kind)}</span>
                  </span>
                  <span className="flex shrink-0 items-center gap-2 text-right text-text-2">
                    <Dot tone={tone} />
                    {!component.enabled ? "Slået fra" : component.consecutive_failure > 0 ? `${component.consecutive_failure} fejl i træk` : component.last_outcome ? componentOutcomeLabel(component.last_outcome) : "OK"}
                  </span>
                  <ChevronRight aria-hidden className="size-4 shrink-0 text-text-3" />
                </Link>
              </li>
            )
          })}
        </ul>
      </Card>
      <div className="flex flex-col gap-6">
        <Card>
          <CardHeader title="Drev og database" action={(h.mounts ?? []).length > 0 ? <Link to="/system/altmount" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Se AltMount</Link> : undefined} />
          <ul className="status-list divide-y divide-line text-sm">
            <li className="flex items-center gap-3 px-5 py-3">
              <Dot tone={h.database_state === "ready" && h.schema_version === h.expected_schema ? "good" : "bad"} />
              <span className="flex-1 font-medium">Database</span>
              <span className="text-text-2">Skema {h.schema_version}/{h.expected_schema} · {h.database_latency_ms} ms</span>
            </li>
            {(h.mounts ?? []).map((mount) => (
              <li key={mount.integration_id} className="flex items-center gap-3 px-5 py-3">
                <Dot tone={mount.state === "available" ? "good" : "bad"} />
                <span className="flex-1 font-medium">{mount.name}</span>
                <span className="break-all text-text-2">{mount.state === "available" ? mount.path : mount.detail || "Utilgængeligt"}</span>
              </li>
            ))}
            {(h.plex_altmount ?? []).map((view) => {
              const line = plexAltMountLine(view)
              return (
                <li key={`${view.plex_id}-${view.path}`} className="flex flex-col gap-1 px-5 py-3">
                  <div className="flex items-center gap-3">
                    <Dot tone={line.tone} />
                    <span className="shrink-0 font-medium">Plex ser AltMount</span>
                    <span className="min-w-0 flex-1 text-right text-text-2 [overflow-wrap:anywhere]">{line.label}</span>
                  </div>
                  {line.detail ? (
                    <p className="pl-5 text-xs text-text-3">
                      {line.detail}{line.tone === "bad" ? <> <a href={plexAltMountGuide} target="_blank" rel="noreferrer" className="font-medium text-accent-strong hover:underline">Se vejledningen</a></> : null}
                    </p>
                  ) : null}
                </li>
              )
            })}
          </ul>
          {(h.plex_altmount ?? []).some((view) => view.state === "missing" || view.state === "unreadable") ? <div className="px-5 pb-5"><PlexAccessFix /></div> : null}
        </Card>
        {info.data ? (
          <Card>
            <CardHeader title="Version" />
            <dl className="kv-grid grid grid-cols-[minmax(7rem,auto)_1fr] gap-x-4 gap-y-2 px-5 py-4 text-sm">
              {([
                ["Version", info.data.version],
                ["Startet", formatDateTime(info.data.started_at)],
                ["Login", info.data.browser_auth === "gateway_basic_auth" ? "Via login foran Media Manager (fx Cosmos)" : info.data.browser_auth],
                ["Papirkurv", `${info.data.recycle_retention_days} dage`],
              ] as Array<[string, ReactNode]>).map(([key, value]) => (
                <div key={key} className="contents">
                  <dt className="text-text-3">{key}</dt>
                  <dd className="min-w-0 break-words">{value}</dd>
                </div>
              ))}
            </dl>
          </Card>
        ) : null}
      </div>
      <SupportFile />
    </div>
  )
}

function SupportFile() {
  const toast = useToast()
  const download = useMutation({
    mutationFn: loadSupportBundle,
    onSuccess: (text) => {
      const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }))
      const link = document.createElement("a")
      link.href = url
      link.download = "media-manager-support.txt"
      link.click()
      window.setTimeout(() => URL.revokeObjectURL(url), 1_000)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  return (
    <Card className="xl:col-span-2">
      <CardHeader title="Supportfil" description="En tekstfil med problemer, version og forbindelsers tilstand, til når du beder om hjælp. Nøgler og adgangskoder fjernes automatisk, men læs filen igennem, før du deler den." action={<Button busy={download.isPending} onClick={() => download.mutate()}>Hent supportfil</Button>} />
    </Card>
  )
}

function Queue() {
  const query = useQuery({ queryKey: ["system", "queue"], queryFn: ({ signal }) => loadQueue(signal), refetchInterval: 15_000 })
  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (!query.data) return <Card><ListSkeleton /></Card>
  const q = query.data
  return (
    <Card>
      <CardHeader title="Baggrundskø" description={`${pluralize(q.completed_last_hour, "opgave", "opgaver")} løst den seneste time · ${formatNumber(q.due)} klar · ${formatNumber(q.scheduled)} planlagt · ${formatNumber(q.retrying)} prøver igen`} />
      {q.background_tasks_enabled === false ? (
        <p className="border-b border-line bg-surface-2 px-5 py-3 text-sm text-text-2">
          <strong className="text-text">Baggrundsarbejdet er slået fra.</strong> Serveren gemmer opgaverne i køen. Når baggrundsarbejdet starter igen, kan den behandle ventende søgninger og hentninger.
        </p>
      ) : null}
      <div className="overflow-x-auto" tabIndex={0} role="region" aria-label="Køen pr. opgavetype">
        <table className="table w-full text-sm sm:min-w-[36rem]">
          <thead className="text-left text-text-3">
            <tr className="border-b border-line">
              <th className="py-2 pl-5 pr-2 font-medium sm:px-5">Opgave</th>
              <th className="px-2 py-2 text-right align-bottom font-medium sm:px-3">Klar</th>
              <th className="px-2 py-2 text-right align-bottom font-medium sm:px-3">I gang</th>
              <th className="px-2 py-2 text-right align-bottom font-medium sm:px-3">Prøver igen</th>
              <th className="px-2 py-2 text-right align-bottom font-medium sm:px-3">Planlagt</th>
              <th className="hidden px-5 py-2 font-medium sm:table-cell">Ældste klar</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {q.by_type.map((row) => (
              <tr key={row.event_type}>
                <td className="py-2 pl-5 pr-2 sm:px-5" title={row.event_type}>{queueEventLabel(row.event_type)}</td>
                <td className="tabular px-2 py-2 text-right sm:px-3">{formatNumber(row.due)}</td>
                <td className="tabular px-2 py-2 text-right sm:px-3">{formatNumber(row.leased)}</td>
                <td className={cx("tabular px-2 py-2 text-right sm:px-3", row.retrying > 0 && "text-warn")}>{formatNumber(row.retrying)}</td>
                <td className="tabular px-2 py-2 text-right sm:px-3">{formatNumber(row.scheduled)}</td>
                <td className="hidden px-5 py-2 text-text-2 sm:table-cell">{row.oldest_due_at ? formatRelative(row.oldest_due_at) : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="px-5 pb-3 text-xs text-text-3 sm:hidden">Træk til siden for at se alle kolonner.</p>
      <QueueTimings queue={q} />
    </Card>
  )
}

function BackupFact({ tone, label, children }: { tone: Tone; label: string; children: ReactNode }) {
  return (
    <div className="rounded-xl border border-line bg-surface-2/50 px-4 py-3">
      <div className="flex items-center gap-2 text-xs font-medium uppercase tracking-wide text-text-3"><Dot tone={tone} />{label}</div>
      <div className="mt-1 text-sm text-text">{children}</div>
    </div>
  )
}

function Backups() {
  const [showDeleted, setShowDeleted] = useState(false)
  const queryClient = useQueryClient()
  const toast = useToast()
  const query = useQuery({ queryKey: ["backups"], queryFn: ({ signal }) => loadBackups(signal), refetchInterval: 30_000 })
  const create = useMutation({
    mutationFn: createBackup,
    onSuccess: async () => { toast("good", "Backup er sat i kø. Den bliver kontrolleret med en prøve-gendannelse."); await queryClient.invalidateQueries({ queryKey: ["backups"] }) },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const retryOffsite = useMutation({
    mutationFn: retryBackupOffsite,
    onSuccess: async () => { toast("good", "Ekstern kopiering er sat i kø igen."); await queryClient.invalidateQueries({ queryKey: ["backups"] }) },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (!query.data) return <Card><ListSkeleton /></Card>
  const b = query.data
  const copiedAt = latestExternalCopy(b.records)
  const restoredAt = latestRestoreTest(b.records)
  const records = b.records.slice(0, 30)
  const kept = records.filter((record) => !record.local_file_deleted || confirmedExternalCopy(record))
  const latestKept = kept[0]
  // Deleted backups say little; they fold away while kept ones exist.
  const visibleRecords = showDeleted || kept.length === 0 ? records : kept
  const hiddenDeleted = records.length - visibleRecords.length
  return (
    <Card>
      <CardHeader
        title="Backup"
        description="Krypterede databasebackups med prøvegendannelse i en isoleret database."
        action={<Button variant="primary" busy={create.isPending} disabled={!b.configured} onClick={() => create.mutate()}>Tag backup nu</Button>}
      />
      {!b.configured ? <p className="px-5 pb-3 text-sm text-warn">Backups er slået fra, fordi serveren ikke har en backup-nøgle (BACKUP_ENCRYPTION_KEY).</p> : null}
      <div className="backup-facts grid gap-3 px-5 py-4 sm:grid-cols-3">
        <BackupFact tone={latestKept ? (latestKept.state === "verified" ? "good" : latestKept.state === "failed" ? "bad" : "info") : "warn"} label="Seneste backup">
          {latestKept ? `${formatDateTime(latestKept.completed_at ?? latestKept.created_at)} · ${formatBytes(latestKept.size_bytes)}` : "Ingen backup gemt på serveren"}
        </BackupFact>
        <BackupFact tone={restoredAt ? "good" : "warn"} label="Prøvegendannelse">
          {restoredAt ? `Seneste prøvegendannelse af databasen: ${formatDateTime(restoredAt)}.` : "Ingen prøvegendannelse af databasen er gennemført endnu."}
        </BackupFact>
        <BackupFact tone={copiedAt ? "good" : b.offsite.configured ? "info" : "neutral"} label="Ekstern kopi">
          <span className="block">{b.offsite.configured ? "Ekstern kopiering er sat op." : "Ekstern kopiering er ikke sat op."}</span>
          <span className="block">{copiedAt ? `Senest bekræftede eksterne kopi: ${formatDateTime(copiedAt)}.` : "Ingen gennemført ekstern kopi er dokumenteret i den viste backupliste."}</span>
        </BackupFact>
      </div>
      <div className="mx-5 mb-4 space-y-1 rounded-xl bg-surface-2 px-4 py-3 text-xs text-text-2">
        <p>Backup indeholder kun databasen. Medier, filer, <code>.env</code>, <code>.env.integrations</code> og <code>.env.stremio</code> er ikke med. Under <code>/var/lib/media-manager/stremio</code> ligger også den aktive katalogopsætning (<code>config/catalogs.json</code> og <code>config/catalogs-kids.json</code>), egne billeder til samlinger (<code>state/art</code> og <code>state-kids/art</code>) og de automatisk lavede adgangsnøgler til Stremio og Nuvio (<code>addon-token</code> og <code>kids-addon-token</code>). Har du selv sat <code>STREMIO_ADDON_TOKEN</code> eller <code>STREMIO_KIDS_ADDON_TOKEN</code>, står de i <code>.env.stremio</code>. Gem dem særskilt. Uden de samme nøgler får Stremio og Nuvio nye adresser, og de installerede links virker ikke længere.</p>
        <p>Gem backup-nøglen og nøglen til gemte forbindelser sikkert uden for serveren. Backup-nøglen åbner backupfilen; forbindelsernes nøgle åbner de gemte adgangsoplysninger.</p>
      </div>
      {b.configured ? <p className="px-5 pb-3 text-sm text-text-2">{backupScheduleText(b.schedule)}</p> : null}
      {b.configured && b.key_file ? <p className="px-5 pb-3 text-sm text-text-2">Backup-nøglen blev lavet automatisk og ligger i <code className="break-all">{b.key_file}</code> i API-containeren. Gem en kopi et sikkert sted: uden den kan en backup ikke gendannes på en anden server.</p> : null}
      {b.records.length === 0 ? <Empty title="Ingen backups endnu" /> : null}
      {visibleRecords.length > 0 ? (
        <>
          <div className="overflow-x-auto border-t border-line" tabIndex={0} role="region" aria-label="Backups">
            <table className="table w-full text-left text-sm sm:min-w-[52rem]">
              <thead className="text-xs text-text-3">
                <tr className="border-b border-line">
                  <th scope="col" className="px-5 py-2 font-medium">Status</th>
                  <th scope="col" className="px-3 py-2 font-medium">Dato</th>
                  <th scope="col" className="px-3 py-2 font-medium">Størrelse</th>
                  <th scope="col" className="px-3 py-2 font-medium">Ekstern kopi</th>
                  <th scope="col" className="px-5 py-2 text-right font-medium">Fil</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {visibleRecords.map((record) => {
                  const copyState = externalCopyState(record, b.offsite.configured)
                  const showExternal = (!record.local_file_deleted || confirmedExternalCopy(record)) && copyState !== "not_configured"
                  return (
                    <tr key={record.id} className="align-top">
                      <td className="px-5 py-3"><Badge tone={record.local_file_deleted ? "neutral" : record.state === "verified" ? "good" : record.state === "failed" ? "bad" : "info"}>{backupStateLabel(record.state, record.local_file_deleted)}</Badge></td>
                      <td className="px-3 py-3">{formatDateTime(record.completed_at ?? record.created_at)}{record.automatic ? <span className="ml-2 text-text-3">Automatisk</span> : null}</td>
                      <td className="tabular px-3 py-3 text-text-3">{formatBytes(record.size_bytes)}</td>
                      <td className="px-3 py-3 text-text-2">
                        {showExternal ? (
                          <div className="flex flex-wrap items-center gap-2">
                            <span>{externalCopyLabel(copyState)}</span>
                            {record.state === "verified" && !record.local_file_deleted && copyState === "failed" ? (
                              <Button busy={retryOffsite.isPending && retryOffsite.variables === record.id} onClick={() => retryOffsite.mutate(record.id)}>Prøv ekstern kopi igen</Button>
                            ) : null}
                          </div>
                        ) : null}
                        {record.offsite_error ? <span className="block break-words text-bad">{record.offsite_error}</span> : null}
                        {record.last_error ? <span className="block break-words text-bad">{record.last_error}</span> : null}
                      </td>
                      <td className="px-5 py-3 text-right">
                        {backupDownloadable(record) ? (
                          <a
                            href={backupDownloadHref(record.id)}
                            download={record.filename ?? ""}
                            aria-label={`Hent fil: backup fra ${formatDateTime(record.completed_at ?? record.created_at)}`}
                            className="inline-flex h-10 items-center gap-1.5 rounded-lg border border-line bg-surface px-3 text-xs font-medium text-text transition-colors hover:bg-surface-2 sm:h-8"
                          >
                            <Download aria-hidden className="size-3.5" />
                            Hent fil
                          </a>
                        ) : null}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
          <p className="px-5 pb-3 text-xs text-text-3 sm:hidden">Træk til siden for at se alle kolonner.</p>
        </>
      ) : null}
      {hiddenDeleted > 0 ? (
        <div className="border-t border-line px-5 py-3">
          <button type="button" className="text-sm font-medium text-accent-strong hover:underline" onClick={() => setShowDeleted(true)}>Vis {formatNumber(hiddenDeleted)} ældre backups, hvor filen er slettet</button>
        </div>
      ) : null}
    </Card>
  )
}

const repairState: Record<string, string> = { open: "Åben", searching: "Søger", resolved: "Repareret", repaired: "Repareret", needs_attention: "Kræver handling", not_found: "Intet fundet", skipped: "Sprunget over", cancelled: "Annulleret" }
const repairDone = new Set(["resolved", "repaired", "not_found", "skipped", "cancelled"])

function repairTone(state: string): Tone {
  if (state === "resolved" || state === "repaired") return "good"
  if (state === "not_found" || state === "needs_attention") return "warn"
  return state === "skipped" || state === "cancelled" ? "neutral" : "info"
}

function Repairs() {
  const query = useQuery({ queryKey: ["repairs"], queryFn: ({ signal }) => loadRepairs(signal), refetchInterval: 60_000 })
  // Cases still being worked on first; the API already orders each part newest first.
  const repairs = useMemo(() => [...(query.data ?? [])].sort((a, b) => Number(repairDone.has(a.state)) - Number(repairDone.has(b.state))), [query.data])
  const { shown, remaining, showMore } = useShowMore(repairs, 50)
  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (!query.data) return <Card><ListSkeleton /></Card>
  return (
    <Card>
      <CardHeader title="Reparationer" description="Filer, som AltMount har meldt ødelagte eller har fjernet, eller som mangler dansk tale. Media Manager finder selv en erstatning." />
      {query.data.length === 0 ? <Empty title="Ingen reparationer" /> : null}
      <ul className="status-list divide-y divide-line">
        {shown.map((repair) => (
          <li key={repair.id} className="px-5 py-3 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <span className="min-w-0 font-medium [overflow-wrap:anywhere]">
                {repair.media_id ? (
                  <Link to={titleHref(repair.media_id)} className="inline-flex min-h-10 min-w-10 items-center hover:underline">{repair.title || repair.altmount_file_path.split("/").pop()}</Link>
                ) : (
                  repair.title || repair.altmount_file_path.split("/").pop()
                )}
                {repair.title && scopeLabel(repair.variant) ? <span className="font-normal text-text-3"> · {scopeLabel(repair.variant)}</span> : null}
              </span>
              <Badge tone={repairTone(repair.state)}>{repairState[repair.state] ?? humanize(repair.state)}</Badge>
              <Badge>{repairReasonLabel(repair.reason)}</Badge>
              {repair.repair_workflow_id ? <Link to={workflowHref({ id: repair.repair_workflow_id })} className="ml-auto inline-flex min-h-10 items-center font-medium text-accent-strong hover:underline">Arbejde</Link> : null}
            </div>
            <div className="mt-0.5 text-xs text-text-3 [overflow-wrap:anywhere]">Oprettet {formatRelative(repair.created_at)}{repair.detail ? ` · ${translateDetail(repair.detail)}` : ""}</div>
          </li>
        ))}
      </ul>
      <ShowMore remaining={remaining} onClick={showMore} />
    </Card>
  )
}

const recycleState: Record<string, string> = { planned: "Flyttes til papirkurven", retained: "I papirkurven", restore_planned: "Gendannes", purge_planned: "Slettes endeligt", awaiting_confirmation: "Venter på dig", failed: "Fejlet" }

/** Deleted titles, one row per delete, newest first. */
function RecycleBin() {
  const [adopted, setAdopted] = useState<{ entry: APIRecycleEntry; action: "restore" | "purge" } | null>(null)
  const queryClient = useQueryClient()
  const toast = useToast()
  const query = useQuery({ queryKey: ["recycle"], queryFn: ({ signal }) => loadRecycle(signal), refetchInterval: 30_000 })
  const restore = useMutation({
    mutationFn: (entry: APIRecycleEntry) => restoreRecycle(entry.id),
    onSuccess: async (_, entry) => {
      toast("good", `${entry.media_title} bliver gendannet. Den er tilbage i Plex om lidt.`)
      await invalidateRecycleMutation(queryClient)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (!query.data) return <Card><ListSkeleton /></Card>
  const cycles = new Map<string, APIRecycleEntry[]>()
  for (const entry of query.data) {
    if (entry.purpose !== "media_delete" || entry.state === "restored" || entry.state === "purged") continue
    cycles.set(entry.cycle_id, [...(cycles.get(entry.cycle_id) ?? []), entry])
  }
  const groups = [...cycles.values()].sort((a, b) => b[0].created_at.localeCompare(a[0].created_at))
  return (
    <Card>
      <CardHeader title="Papirkurv" description="Slettede titler. De kan gendannes i 30 dage; derefter fjernes linkene for altid. Selve filerne i AltMount bliver aldrig slettet." />
      {groups.length === 0 ? <Empty title="Papirkurven er tom" icon={<Trash2 className="size-8" />} /> : null}
      <ul className="status-list divide-y divide-line">
        {groups.map((entries) => {
          const first = entries[0]
          const restorable = entries.every((entry) => entry.entry_kind === "link" && entry.state === "retained")
          const state = entries.every((entry) => entry.state === first.state) ? recycleState[first.state] ?? humanize(first.state) : "Flere tilstande"
          return (
            <li key={first.cycle_id} className="flex flex-wrap items-center gap-3 px-5 py-3 text-sm">
              <div className="min-w-0 flex-1">
                <div className="font-medium">{first.media_title}</div>
                <div className="text-xs text-text-3">Slettet {formatRelative(first.created_at)} · {pluralize(entries.length, "fil", "filer")} · gemmes til {formatDateTime(first.purge_after)}</div>
              </div>
              <Badge tone={first.state === "failed" ? "bad" : "neutral"}>{state}</Badge>
              {restorable ? <Button className="h-10 text-xs sm:h-8" busy={restore.isPending && restore.variables?.cycle_id === first.cycle_id} onClick={() => restore.mutate(first)}>Gendan</Button> : null}
              {entries.some((entry) => entry.entry_kind === "real_file" && entry.state === "retained") ? (
                <>
                  <Button className="h-10 text-xs sm:h-8" onClick={() => setAdopted({ entry: entries.find((entry) => entry.entry_kind === "real_file" && entry.state === "retained")!, action: "restore" })}>Gendan fil</Button>
                  <Button variant="ghost" className="h-10 text-xs text-bad sm:h-8" onClick={() => setAdopted({ entry: entries.find((entry) => entry.entry_kind === "real_file" && entry.state === "retained")!, action: "purge" })}>Slet for altid</Button>
                </>
              ) : null}
            </li>
          )
        })}
      </ul>
      <AdoptedFileDialog target={adopted} onClose={() => setAdopted(null)} />
    </Card>
  )
}

const restoreAdoptedPhrase = "RESTORE RETAINED ADOPTED FILE AFTER PLEX VERIFICATION"
const purgeAdoptedPhrase = "PURGE RETAINED ADOPTED FILE"

/** An overtaget (adopted) real file in the recycle bin: restore it, or delete it for good. */
function AdoptedFileDialog({ target, onClose }: { target: { entry: APIRecycleEntry; action: "restore" | "purge" } | null; onClose: () => void }) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const [understood, setUnderstood] = useState(false)
  const run = useMutation({
    mutationFn: () => target!.action === "restore" ? restoreAdoptedFiles(target!.entry.id, restoreAdoptedPhrase) : confirmRealFilePurge(target!.entry.id, purgeAdoptedPhrase),
    onSuccess: async () => {
      toast("good", target!.action === "restore" ? `${target!.entry.media_title} bliver lagt tilbage og tjekket i Plex.` : `Filen til ${target!.entry.media_title} er slettet for altid.`)
      setUnderstood(false)
      onClose()
      await invalidateRecycleMutation(queryClient)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  if (!target) return null
  const purge = target.action === "purge"
  return (
    <Dialog
      open
      onClose={() => { if (!run.isPending) { setUnderstood(false); onClose() } }}
      title={purge ? `Slet filen til ${target.entry.media_title} for altid?` : `Læg filen til ${target.entry.media_title} tilbage?`}
      footer={<>
        <Button variant="ghost" disabled={run.isPending} onClick={() => { setUnderstood(false); onClose() }}>Fortryd</Button>
        <Button variant={purge ? "danger" : "primary"} busy={run.isPending} disabled={purge && !understood} onClick={() => run.mutate()}>{purge ? "Slet for altid" : "Læg tilbage"}</Button>
      </>}
    >
      <div className="space-y-3 text-sm text-text-2">
        <p>Det er en fil, du selv havde i biblioteket, og som Media Manager overtog: <span className="break-all font-mono text-xs">{target.entry.original_relative}</span></p>
        {purge ? (
          <label className="flex items-start gap-2 font-medium text-text">
            <input type="checkbox" checked={understood} onChange={(event) => setUnderstood(event.target.checked)} className="mt-0.5" />
            Jeg forstår, at filen slettes fra disken og ikke kan fås tilbage.
          </label>
        ) : <p>Filen lægges tilbage på sin plads, og Media Manager tjekker bagefter, at Plex kan se den.</p>}
      </div>
    </Dialog>
  )
}

function ActivityLog() {
  const query = useQuery({ queryKey: ["activity"], queryFn: ({ signal }) => loadActivity(signal), refetchInterval: 30_000 })
  const { shown, remaining, showMore } = useShowMore(query.data ?? [], 50)
  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (!query.data) return <Card><ListSkeleton /></Card>
  return (
    <Card>
      <CardHeader title="Aktivitet" description="De seneste ændringer og handlinger, nyeste først." />
      {query.data.length === 0 ? <Empty title="Ingen aktivitet endnu" /> : null}
      <ul className="timeline divide-y divide-line">
        {shown.map((entry) => (
          <li key={entry.id} className="flex items-start gap-3 px-5 py-2.5 text-sm transition-colors hover:bg-surface-2">
            <div className="min-w-0 flex-1">
              <div className="[overflow-wrap:anywhere]">
                <span title={entry.action}>{activityLabel(entry.action)}</span>
                {entry.title ? (
                  <>
                    <span className="text-text-3"> · </span>
                    {entry.media_id ? <Link to={titleHref(entry.media_id)} className="inline-flex min-h-10 min-w-10 items-center font-medium hover:underline">{entry.title}</Link> : <span className="font-medium">{entry.title}</span>}
                    {scopeLabel(entry.variant) ? <span className="text-text-3"> · {scopeLabel(entry.variant)}</span> : null}
                  </>
                ) : null}
              </div>
              <div className="mt-0.5 text-xs text-text-3">{formatRelative(entry.occurred_at)} · {activityActorLabel(entry.actor)}</div>
            </div>
            {entry.aggregate_type === "workflow" && entry.aggregate_id ? <Link to={workflowHref({ id: entry.aggregate_id })} className="inline-flex min-h-10 shrink-0 items-center text-accent-strong hover:underline">Arbejde</Link> : null}
          </li>
        ))}
      </ul>
      <ShowMore remaining={remaining} onClick={showMore} />
    </Card>
  )
}

