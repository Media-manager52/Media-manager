import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { ChevronDown } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import { deleteIntegration, deleteReleaseBlock, loadIndexers, loadOldBoysCredentialStatus, loadReleaseBlocks, saveOldBoysCredentials, updateIndexer, type APIIndexerUsage } from "@/api/client"
import { BlockReleaseDialog } from "@/components/release-block"
import { AddIndexerDialog, DeleteSettingDialog, IndexerSetupActions } from "@/components/setup-forms"
import { chipColor, IconChip, initials } from "@/components/icon-chip"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader, Dialog, Empty, ErrorBox, PageHeader, Progress, ShowMore, ListSkeleton } from "@/components/ui"
import { ProwlarrImportCard } from "@/components/prowlarr-import"
import { formatDateTime, formatNumber, formatRelative } from "@/format"
import { errorMessage, releaseBlockScopeLabel } from "@/i18n"
import { invalidateOldBoysMutation } from "@/lib/cache"
import { titleHref } from "@/lib/links"
import { useShowMore } from "@/lib/show-more"

export function SourcesPage() {
  const query = useQuery({ queryKey: ["indexers"], queryFn: ({ signal }) => loadIndexers(signal), refetchInterval: 60_000 })
  const items = [...(query.data ?? [])].sort((a, b) => Number(b.enabled) - Number(a.enabled) || a.name.localeCompare(b.name, "da"))
  const [adding, setAdding] = useState(false)
  const activeCount = items.filter((item) => item.enabled).length
  const issueCount = items.filter((item) => item.enabled && (item.pacing.consecutive_failures > 0 || isFuture(item.pacing.cooldown_until) || item.effective_budget?.queries.blocked || item.effective_budget?.grabs.blocked)).length
  const remainingQueries = items.filter((item) => item.enabled).reduce((sum, item) => sum + (item.effective_budget?.queries.remaining ?? item.usage.queries_remaining), 0)
  return (
    <>
      <PageHeader title="Kilder" description="Indexerne, Media Manager søger hos, hvor meget af dagens grænse der er brugt, og hvor mange downloads fra hver der blev godkendt. Grænserne gælder et rullende døgn." actions={<Button variant="primary" onClick={() => setAdding(true)}>Tilføj indexer</Button>} />
      {adding ? <AddIndexerDialog onClose={() => setAdding(false)} /> : null}
      {query.error ? <ErrorBox error={query.error} retry={() => query.refetch()} /> : null}
      {query.isPending ? <Card><ListSkeleton rows={6} /></Card> : null}
      {items.length > 1 ? (
        <div className="mb-4 flex flex-wrap items-center gap-x-4 gap-y-1.5 rounded-2xl border border-line bg-surface-2 px-4 py-2.5 text-xs text-text-2">
          <span><strong className="font-semibold text-text">{formatNumber(activeCount)}</strong> aktive</span>
          {issueCount > 0 ? <span className="text-warn"><strong className="font-semibold">{formatNumber(issueCount)}</strong> på pause eller med fejl</span> : null}
          <span className="tabular"><strong className="font-semibold text-text">{formatNumber(remainingQueries)}</strong> søgninger tilbage i dag</span>
        </div>
      ) : null}
      {!query.isPending && !query.error && items.length === 0 ? <Card className="mb-4"><Empty title="Ingen indexere endnu">Tryk "Tilføj indexer" for at vælge en fra listen. Media Manager søger kun hos indexere, der er sat op her.</Empty></Card> : null}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {items.map((indexer) => <IndexerCard key={indexer.id} indexer={indexer} />)}
      </div>
      <OldBoysCard />
      <ReleaseBlocklistCard />
      <div className="mt-6"><ProwlarrImportCard /></div>
    </>
  )
}

function IndexerCard({ indexer }: { indexer: APIIndexerUsage }) {
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const shownName = indexer.name.replace(/\s*\{DK\}\s*/i, "")
  const { budget, usage, pacing } = indexer
  const queries = indexer.effective_budget?.queries ?? { limit: budget.query_limit, used: usage.queries_used, remaining: usage.queries_remaining, blocked: usage.queries_remaining === 0 }
  const grabs = indexer.effective_budget?.grabs ?? { limit: budget.grab_limit, used: usage.grabs_used, remaining: usage.grabs_remaining, blocked: usage.grabs_remaining === 0 }
  const quotaBlocked = queries.blocked || grabs.blocked
  const usedShare = queries.limit ? queries.used / queries.limit : 0
  const failing = pacing.consecutive_failures > 0
  const cooling = isFuture(pacing.cooldown_until)
  const outcomes = indexer.search_outcomes_24h ?? []
  const countOf = (state: string) => outcomes.filter((entry) => entry.state === state).reduce((sum, entry) => sum + entry.count, 0)
  const succeeded = countOf("succeeded")
  const deferred = countOf("deferred")
  const failed = countOf("failed")
  const downloads = indexer.downloads_30d
  const newUploads = indexer.enabled ? indexer.new_uploads : undefined
  const newUploadsFailed = newUploads?.last_outcome != null && newUploads.last_outcome !== "ok" && newUploads.last_outcome !== "deferred"
  return (
    <Card className={!indexer.enabled ? "bg-surface-2/60" : undefined}>
      <div className="flex flex-wrap items-start justify-between gap-3 px-5 pt-4">
        <div className="flex min-w-0 items-start gap-3">
          <IconChip color={chipColor(indexer.name)}>{initials(indexer.name)}</IconChip>
          <div className="min-w-0">
            <h2 className="font-semibold">{indexer.name.replace(/\s*\{DK\}\s*/i, "")}</h2>
            <div className="mt-1 flex flex-wrap gap-1.5">
              {!indexer.enabled ? <Badge>Slået fra</Badge> : failing ? <Badge tone="bad">{pacing.consecutive_failures} fejl i træk</Badge> : quotaBlocked ? <Badge tone="warn">Kvote opbrugt</Badge> : cooling ? <Badge tone="warn">Holder pause</Badge> : <Badge tone="good">Kører</Badge>}
              {!indexer.commissioned && indexer.enabled ? <Badge tone="warn">Ikke godkendt</Badge> : null}
              <Badge>{indexer.kind === "oldboys" ? "OldBoys" : "Newznab"}</Badge>
            </div>
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          <IndexerSetupActions integration={indexer} commissioned={indexer.commissioned} />
          <Button variant="ghost" className="h-10 text-xs sm:h-8" onClick={() => setEditing(true)}>Rediger</Button>
          {!indexer.enabled ? <Button variant="ghost" className="h-10 text-xs sm:h-8" aria-label={`Slet ${shownName}`} onClick={() => setDeleting(true)}>Slet</Button> : null}
        </div>
        {deleting ? (
          <DeleteSettingDialog title={`Slet indexeren ${shownName}?`} confirm="Slet indexer" done={`${shownName} er slettet.`} action={() => deleteIntegration(indexer.id)} onClose={() => setDeleting(false)}>
            <p>Indexeren og dens gemte nøgle fjernes helt. Det kan kun lade sig gøre, når den aldrig har søgt eller leveret noget. En indexer, der har været i brug, kan slås fra, men ikke slettes.</p>
          </DeleteSettingDialog>
        ) : null}
      </div>
      <div className="space-y-3 px-5 py-4 text-sm">
        <div>
          <div className="mb-1 flex justify-between"><span className="text-text-2">Søgninger</span><span className="tabular">{formatNumber(queries.used)} / {formatNumber(queries.limit)}</span></div>
          <Progress value={queries.used} max={queries.limit} tone={usedShare > 0.9 ? "bad" : usedShare > 0.7 ? "warn" : "info"} label="Søgninger brugt" />
        </div>
        <div>
          <div className="mb-1 flex justify-between"><span className="text-text-2">Hentninger (NZB)</span><span className="tabular">{formatNumber(grabs.used)} / {formatNumber(grabs.limit)}</span></div>
          <Progress value={grabs.used} max={grabs.limit} tone={grabs.blocked ? "warn" : "info"} label="Hentninger brugt" />
        </div>
        {indexer.effective_budget ? <p className="text-xs text-text-3">Tilbage nu: {formatNumber(queries.remaining)} søgninger · {formatNumber(grabs.remaining)} hentninger.</p> : null}
        {queries.blocked ? <p className="rounded-xl border border-warn/30 bg-warn-soft px-3 py-2 text-xs text-warn">Søgninger venter på ledig kvote{queries.retry_at ? ` · prøver tidligst ${formatDateTime(queries.retry_at)}` : ""}.</p> : null}
        {grabs.blocked ? <p className="rounded-xl border border-warn/30 bg-warn-soft px-3 py-2 text-xs text-warn">Hentninger venter på ledig kvote{grabs.retry_at ? ` · prøver tidligst ${formatDateTime(grabs.retry_at)}` : ""}.</p> : null}
        {downloads ? (
          <div>
            <div className="mb-1 flex justify-between gap-3"><span className="text-text-2" title="Godkendt betyder, at filen blev hentet og bestod kontrollen af sprog og kvalitet.">Godkendte, 30 dage</span><span className="tabular whitespace-nowrap">{downloads.finished ? `${formatNumber(downloads.verified)} af ${formatNumber(downloads.finished)} (${formatNumber(Math.round((downloads.verified / downloads.finished) * 100))} %)` : "Ingen downloads"}</span></div>
            {downloads.finished ? <Progress value={downloads.verified} max={downloads.finished} tone="good" label="Godkendte downloads de seneste 30 dage" /> : null}
          </div>
        ) : null}
        <details className="group">
          <summary className="flex min-h-10 cursor-pointer list-none items-center justify-between gap-2 border-t border-line pt-3 text-xs font-medium text-text-2 hover:text-text [&::-webkit-details-marker]:hidden">
            Flere detaljer
            <ChevronDown aria-hidden className="size-4 shrink-0 transition-transform group-open:rotate-180" />
          </summary>
          <div className="space-y-2 pt-3 text-xs text-text-3">
            {indexer.effective_budget ? <p>Egne reservationer: {formatNumber(usage.queries_used)} søgninger · {formatNumber(usage.grabs_used)} hentninger.</p> : null}
            {([ ["Søgninger", indexer.provider_counters?.queries], ["Hentninger", indexer.provider_counters?.grabs] ] as const).map(([label, counter]) => counter ? <p key={label}>{label} hos kilden: {counter.used == null ? "forbrug ikke oplyst" : formatNumber(counter.used)} / {formatNumber(counter.count_maximum ?? counter.maximum)}{counter.observed_at ? ` · aflæst ${formatRelative(counter.observed_at)}` : ` · grænse aflæst ${formatRelative(counter.maximum_observed_at)}`}{counter.observed_at && counter.observed_at !== counter.maximum_observed_at ? ` · seneste grænse ${formatNumber(counter.maximum)} aflæst ${formatRelative(counter.maximum_observed_at)}` : ""}</p> : null)}
            <div className="grid gap-x-4 gap-y-1 sm:grid-cols-2">
              <span>Automatiske søgninger tilbage: {formatNumber(usage.background_queries_remaining)}</span>
              {outcomes.length ? <span className="sm:col-span-2">Sidste døgn: {formatNumber(succeeded)} svar · {formatNumber(deferred)} udsat (grænse/pause){failed ? <> · <span className="font-medium text-bad">{formatNumber(failed)} fejl</span></> : ""}</span> : null}
              {pacing.last_outcome_at ? <span>Seneste svar {formatRelative(pacing.last_outcome_at)}</span> : null}
              {cooling ? <span>Pause til {formatDateTime(pacing.cooldown_until)}</span> : null}
              {newUploads ? (
                <span className={newUploadsFailed ? "text-warn sm:col-span-2" : "sm:col-span-2"} title="Media Manager læser listen over indexerens nyeste uploads. Passer en upload til en titel, der venter, søges titlen med det samme.">
                  {newUploadsFailed ? `Nye uploads kunne ikke læses${newUploads.next_read_at ? ` (prøver igen ${formatRelative(newUploads.next_read_at)})` : ""}` : `Nye uploads læst ${newUploads.last_read_at ? formatRelative(newUploads.last_read_at) : "snart"}`}
                  {newUploads.matches_24h ? ` · ${formatNumber(newUploads.matches_24h)} passede til ventende titler sidste døgn` : ""}
                  {newUploads.gap_reads ? ` · ${formatNumber(newUploads.gap_reads)} af ${formatNumber(newUploads.reads ?? 0)} læsninger nåede ikke tilbage til forrige læsning` : ""}
                </span>
              ) : null}
            </div>
          </div>
        </details>
      </div>
      {editing ? <EditIndexer indexer={indexer} onClose={() => setEditing(false)} /> : null}
    </Card>
  )
}

function EditIndexer({ indexer, onClose }: { indexer: APIIndexerUsage; onClose: () => void }) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const [enabled, setEnabled] = useState(indexer.enabled)
  const [queryLimit, setQueryLimit] = useState(String(indexer.budget.query_limit))
  const [grabLimit, setGrabLimit] = useState(String(indexer.budget.grab_limit))
  const [interval, setIntervalMs] = useState(String(indexer.budget.minimum_interval_ms))
  // Only Newznab indexers have a page size; OldBoys answers in its own way.
  const hasPageLimit = indexer.budget.page_limit != null && indexer.budget.page_limit > 0
  const [pageLimit, setPageLimit] = useState(String(indexer.budget.page_limit ?? ""))
  const mutation = useMutation({
    mutationFn: () => updateIndexer(indexer.id, {
      ...(enabled !== indexer.enabled ? { enabled } : {}),
      ...(Number(queryLimit) !== indexer.budget.query_limit ? { query_limit: Number(queryLimit) } : {}),
      ...(Number(grabLimit) !== indexer.budget.grab_limit ? { grab_limit: Number(grabLimit) } : {}),
      ...(Number(interval) !== indexer.budget.minimum_interval_ms ? { minimum_interval_ms: Number(interval) } : {}),
      ...(hasPageLimit && Number(pageLimit) !== indexer.budget.page_limit ? { page_limit: Number(pageLimit) } : {}),
    }),
    onSuccess: async () => {
      toast("good", `${indexer.name.replace(/\s*\{DK\}\s*/i, "")} er opdateret.`)
      onClose()
      await queryClient.invalidateQueries({ queryKey: ["indexers"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const field = "mt-1 h-9 w-full rounded-lg border border-line bg-surface px-3 text-text"
  // Whole numbers above 0, as when the indexer was added; an empty or
  // mistyped field must never be sent.
  const valid = [queryLimit, grabLimit, interval, ...(hasPageLimit ? [pageLimit] : [])].every((value) => /^\d+$/.test(value.trim()) && Number(value) > 0) && (!hasPageLimit || Number(pageLimit) <= 500)
  return (
    <Dialog open onClose={onClose} title={`Rediger ${indexer.name.replace(/\s*\{DK\}\s*/i, "")}`} footer={<><Button variant="ghost" onClick={onClose}>Fortryd</Button><Button variant="primary" busy={mutation.isPending} disabled={!valid} onClick={() => mutation.mutate()}>Gem</Button></>}>
      <div className="space-y-4">
        <label className="flex items-center gap-2 text-text"><input type="checkbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} className="size-4" />Brug denne indexer</label>
        <label className="block">Søgninger pr. døgn<input inputMode="numeric" value={queryLimit} onChange={(event) => setQueryLimit(event.target.value)} className={field} /></label>
        <label className="block">Hentninger pr. døgn<input inputMode="numeric" value={grabLimit} onChange={(event) => setGrabLimit(event.target.value)} className={field} /></label>
        <label className="block">Mindste pause mellem kald (ms)<input inputMode="numeric" value={interval} onChange={(event) => setIntervalMs(event.target.value)} className={field} /></label>
        {hasPageLimit ? <label className="block">Resultater pr. svar (højst 500)<input inputMode="numeric" value={pageLimit} onChange={(event) => setPageLimit(event.target.value)} className={field} /><span className="mt-1 block text-xs text-text-3">Hvor mange udgivelser Media Manager beder om i ét svar. Større svar bruger færre søgninger. Giver indexeren mindre, læser Media Manager bare videre.</span></label> : null}
        {!valid ? <p role="alert" className="text-xs text-bad">Skriv et helt tal over 0 i hvert felt{hasPageLimit ? " (resultater pr. svar højst 500)" : ""}.</p> : null}
        <p className="text-xs text-text-3">Sæt kun grænser, din konto hos indexeren faktisk tillader. Baggrundssøgning må højst bruge 60 % af søgningerne.</p>
      </div>
    </Dialog>
  )
}

function OldBoysCard() {
  const status = useQuery({ queryKey: ["oldboys", "credentials"], queryFn: ({ signal }) => loadOldBoysCredentialStatus(signal) })
  const queryClient = useQueryClient()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const [values, setValues] = useState({ api_token: "", pass_key: "", rss_key: "" })
  const mutation = useMutation({
    mutationFn: () => saveOldBoysCredentials(values),
    onSuccess: async () => {
      toast("good", "OldBoys-nøglerne er gemt krypteret. OldBoys er slået fra, indtil den er godkendt igen.")
      setOpen(false)
      setValues({ api_token: "", pass_key: "", rss_key: "" })
      await invalidateOldBoysMutation(queryClient)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  if (!status.data?.available) return null
  const field = "mt-1 h-9 w-full rounded-lg border border-line bg-surface px-3 font-mono text-text"
  return (
    <Card className="mt-6">
      <CardHeader
        title="OldBoys-nøgler"
        description={status.data.configured ? `Gemt${status.data.updated_at ? ` ${formatDateTime(status.data.updated_at)}` : ""}. Nøglerne vises aldrig igen.` : "Ingen nøgler gemt."}
        action={<Button onClick={() => setOpen(true)}>{status.data.configured ? "Udskift nøgler" : "Tilføj nøgler"}</Button>}
      />
      <Dialog open={open} onClose={() => setOpen(false)} title="OldBoys-nøgler" footer={<><Button variant="ghost" onClick={() => setOpen(false)}>Fortryd</Button><Button variant="primary" busy={mutation.isPending} disabled={!values.api_token || !values.pass_key || !values.rss_key} onClick={() => mutation.mutate()}>Gem krypteret</Button></>}>
        <div className="space-y-3">
          <label className="block">API Token<input type="password" autoComplete="off" value={values.api_token} onChange={(event) => setValues({ ...values, api_token: event.target.value })} className={field} /></label>
          <label className="block">Pass Key (PID)<input type="password" autoComplete="off" value={values.pass_key} onChange={(event) => setValues({ ...values, pass_key: event.target.value })} className={field} /></label>
          <label className="block">RSS Key (RID)<input type="password" autoComplete="off" value={values.rss_key} onChange={(event) => setValues({ ...values, rss_key: event.target.value })} className={field} /></label>
        </div>
      </Dialog>
    </Card>
  )
}

function ReleaseBlocklistCard() {
  const queryClient = useQueryClient()
  const toast = useToast()
  const [adding, setAdding] = useState(false)
  const query = useQuery({ queryKey: ["blocklist"], queryFn: ({ signal }) => loadReleaseBlocks(signal), refetchInterval: 60_000 })
  const remove = useMutation({
    mutationFn: (id: string) => deleteReleaseBlock(id),
    onSuccess: async () => {
      toast("good", "Blokeringen er fjernet.")
      await queryClient.invalidateQueries({ queryKey: ["blocklist"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const items = query.data ?? []
  const { shown, remaining, showMore } = useShowMore(items, 20)
  return (
    <Card className="mt-6">
      <CardHeader
        title="Blokerede udgivelser"
        description="Udgivelser og sæsonpakker, du har bedt Media Manager om at springe over."
        action={<Button onClick={() => setAdding(true)}>Tilføj blokering</Button>}
      />
      {adding ? <BlockReleaseDialog onClose={() => setAdding(false)} /> : null}
      {query.error ? <div className="p-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
      {query.isPending ? <ListSkeleton rows={3} /> : null}
      {!query.isPending && !query.error && items.length === 0 ? (
        <Empty title="Ingen blokerede udgivelser">Media Manager har ingen aktive blokeringer lige nu.</Empty>
      ) : null}
      <ul className="divide-y divide-line">
        {shown.map((block) => (
          <li key={block.id} className="flex flex-wrap items-start gap-3 px-5 py-3 text-sm">
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <Badge tone="warn">{releaseBlockScopeLabel(block.scope)}</Badge>
                <span className="break-all font-medium">{block.release_title}</span>
              </div>
              <div className="mt-1 text-xs text-text-3">
                {block.media_title && block.media_id ? (
                  <>
                    <Link to={titleHref(block.media_id)} className="inline-flex min-h-10 min-w-10 items-center font-medium text-text-2 hover:underline">{block.media_title}</Link>
                    {" · "}
                  </>
                ) : block.media_title ? `${block.media_title} · ` : ""}
                {block.indexer_name ? `${block.indexer_name.replace(/\s*\{DK\}\s*/i, "")} · ` : ""}
                {block.expires_at ? `Udløber ${formatDateTime(block.expires_at)}` : "Uden udløb"}
                {" · oprettet "}
                {formatRelative(block.created_at)}
              </div>
              {block.reason ? <p className="mt-1 break-words text-xs text-text-2">{block.reason}</p> : null}
            </div>
            <Button
              variant="ghost"
              className="h-10 text-xs sm:h-8"
              busy={remove.isPending && remove.variables === block.id}
              onClick={() => remove.mutate(block.id)}
            >
              Fjern
            </Button>
          </li>
        ))}
      </ul>
      <ShowMore remaining={remaining} onClick={showMore} />
    </Card>
  )
}

function isFuture(value: string | undefined): boolean {
  return Boolean(value) && new Date(value!).getTime() > Date.now()
}
