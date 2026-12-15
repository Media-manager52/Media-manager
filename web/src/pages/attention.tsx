import { useQuery } from "@tanstack/react-query"
import { CheckCircle2, ChevronRight } from "lucide-react"
import { useMemo, useState } from "react"
import { Link } from "react-router"

import { loadAttentionWorkflows, loadProblems, type APIProblem, type APIWorkflow } from "@/api/client"
import { BulkActions } from "@/components/bulk-actions"
import { CardGridSkeleton, cornerClass, MediaCard } from "@/components/media-card"
import { Badge, Button, Card, CardHeader, Empty, ErrorBox, PageHeader, SearchField, Segmented } from "@/components/ui"
import { WorkflowActions } from "@/components/workflow-actions"
import { formatRelative, pluralize } from "@/format"
import { attentionLabel, repairReasonLabel, stateLabel, translateDetail } from "@/i18n"
import { describeVariant, titleHref, workflowHref } from "@/lib/links"
import { useShowMore } from "@/lib/show-more"

function problemHref(problem: APIProblem): string {
  switch (problem.area) {
    case "repairs":
      return "/system/reparationer"
    case "outbox":
    case "worker":
      return "/system/koe"
    case "indexers":
      return "/kilder"
    case "backups":
      return "/system/backup"
    case "altmount":
      return "/system/altmount"
    default:
      return "/system"
  }
}

export function AttentionPage() {
  const workflows = useQuery({ queryKey: ["workflows", "attention"], queryFn: ({ signal }) => loadAttentionWorkflows(signal), refetchInterval: 60_000 })
  const problems = useQuery({ queryKey: ["problems"], queryFn: ({ signal }) => loadProblems(signal), refetchInterval: 120_000 })
  const [query, setQuery] = useState("")
  const [reasonFilter, setReasonFilter] = useState("all")
  const groups = useMemo(() => groupByReason(filterByTitle(workflows.data ?? [], query)), [workflows.data, query])
  const activeReason = reasonFilter !== "all" && groups.some(([reason]) => reason === reasonFilter) ? reasonFilter : "all"
  const visibleGroups = activeReason === "all" ? groups : groups.filter(([reason]) => reason === activeReason)
  const systemProblems = (problems.data?.problems ?? []).filter((problem) => problem.area !== "workflows")
  const total = workflows.data?.length ?? 0
  return (
    <>
      <PageHeader
        title="Kræver handling"
        description="Her er alt, der ikke kan komme videre af sig selv. Hver sag viser, hvad der skete, og hvad du kan gøre."
        actions={<SearchField value={query} onChange={setQuery} placeholder="Søg i titler" label="Søg i sager" />}
      />
      {workflows.error ? <ErrorBox error={workflows.error} retry={() => workflows.refetch()} /> : null}
      {problems.error ? <div className="mb-6"><ErrorBox error={problems.error} retry={() => problems.refetch()} /></div> : null}
      {systemProblems.length > 0 ? (
        <Card className="mb-6">
          <CardHeader title="Systemet" description="Problemer, der ikke hører til én bestemt titel." />
          <ul className="divide-y divide-line">
            {systemProblems.map((problem) => (
              <li key={problem.code}>
                <Link to={problemHref(problem)} className="flex flex-wrap items-center gap-3 px-5 py-3 transition-colors hover:bg-surface-2">
                  <Badge tone={problem.level === "error" ? "bad" : "warn"}>{problem.count}</Badge>
                  <div className="min-w-0 flex-1">
                    <div className="font-medium">{problemTitle(problem.title)}</div>
                    {problemDetail(problem.detail) ? <div className="text-sm text-text-2">{problemDetail(problem.detail)}</div> : null}
                  </div>
                  {problem.latest_at ? <span className="text-xs text-text-3">{formatRelative(problem.latest_at)}</span> : null}
                  <ChevronRight aria-hidden className="size-4 shrink-0 text-text-3" />
                </Link>
              </li>
            ))}
          </ul>
        </Card>
      ) : null}
      {groups.length > 1 ? (
        <div className="mb-5">
          <Segmented
            label="Filtrér efter årsag"
            value={activeReason}
            onChange={setReasonFilter}
            options={[
              { value: "all", label: "Alle", count: groups.reduce((sum, [, items]) => sum + items.length, 0) },
              ...groups.map(([reason, items]) => ({ value: reason, label: reason, count: items.length })),
            ]}
          />
        </div>
      ) : null}
      {workflows.isPending ? <CardGridSkeleton /> : null}
      {!workflows.isPending && total === 0 && !workflows.error ? (
        systemProblems.length > 0
          ? <Card><Empty title="Ingen titler kræver dig">Alt arbejde kører eller venter helt normalt. Se systemets problemer ovenfor.</Empty></Card>
          : <Card><Empty title="Intet kræver dig" icon={<CheckCircle2 className="size-8 text-good" />}>Alt arbejde kører eller venter helt normalt på nye udgivelser.</Empty></Card>
      ) : null}
      {total > 0 && groups.length === 0 ? (
        <Card>
          <Empty title="Ingen sager passer til søgningen">
            <div className="mt-3"><Button onClick={() => setQuery("")}>Nulstil søgning</Button></div>
          </Empty>
        </Card>
      ) : null}
      <div className="flex flex-col gap-10">
        {visibleGroups.map(([reason, items]) => <AttentionGroup key={reason} reason={reason} items={items} />)}
      </div>
    </>
  )
}

function AttentionGroup({ reason, items }: { reason: string; items: APIWorkflow[] }) {
  const { shown, remaining, showMore } = useShowMore(items, 18)
  return (
    <section aria-label={reason}>
      <div className="mb-3 flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-lg font-semibold tracking-tight">{reason}</h2>
          <p className="text-sm text-text-3">{pluralize(items.length, "sag", "sager")}</p>
        </div>
        <BulkActions workflows={items} />
      </div>
      <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {shown.map((workflow) => <AttentionItem key={workflow.id} workflow={workflow} />)}
      </ul>
      {remaining > 0 ? <div className="mt-4 flex justify-center"><Button onClick={showMore}>Vis flere ({remaining.toLocaleString("da-DK")} tilbage)</Button></div> : null}
    </section>
  )
}

function AttentionItem({ workflow }: { workflow: APIWorkflow }) {
  const detail = workflow.attention_detail ? translateDetail(workflow.attention_detail) : ""
  return (
    <MediaCard
      backdrop={workflow.backdrop_url}
      poster={workflow.poster_url}
      title={<Link to={titleHref(workflow.media_id)} className="py-2.5 hover:underline">{workflow.title}{workflow.year ? <span className="font-normal text-white/75"> ({workflow.year})</span> : null}</Link>}
      subtitle={`${describeVariant(workflow)} · ${stateLabel(workflow.state)} · ændret ${formatRelative(workflow.updated_at)}`}
      corner={<Link to={workflowHref(workflow)} className={cornerClass}>Detaljer</Link>}
    >
      {workflow.ready_release_title ? (
        <div className="flex items-center gap-2">
          <Badge tone="good">Ny udgivelse klar</Badge>
        </div>
      ) : null}
      {detail ? <p title={detail} className="line-clamp-4 break-words text-sm text-text-2">{detail}</p> : null}
      <div className="mt-auto">
        <WorkflowActions workflow={workflow} compact />
      </div>
    </MediaCard>
  )
}

const workerTasks: Record<string, string> = {
  "Search requested": "søgning",
  "Release.retrieve requested": "hentning af NZB",
  "Altmount.reconcile requested": "tjek af AltMount",
  "Library.publish requested": "udgivelse til biblioteket",
  "Plex.scan requested": "Plex-scanning",
}

/** Danish for the system problems; anything else is shown as written. */
function problemTitle(title: string): string {
  const retrying = title.match(/^Worker retrying: (.+)$/)
  if (retrying) return `Baggrundsopgave prøver igen: ${workerTasks[retrying[1]] ?? retrying[1]}`
  const repair = title.match(/^Repair: (.+)$/)
  if (repair) return `Reparation: ${repairReasonLabel(repair[1].toLowerCase().replaceAll(" ", "_"))}`
  return title
}

function problemDetail(detail: string | undefined): string {
  // The worker records only an error's Go type when it has no safe code;
  // that says nothing to a person.
  if (!detail || /^\*?[a-z][a-z0-9]*\.[A-Za-z][A-Za-z0-9]*$/.test(detail)) return ""
  return translateDetail(detail)
}

function filterByTitle(items: APIWorkflow[], query: string): APIWorkflow[] {
  const needle = query.trim().toLocaleLowerCase("da")
  if (!needle) return items
  return items.filter((item) => item.title.toLocaleLowerCase("da").includes(needle))
}

function groupByReason(items: APIWorkflow[]): Array<[string, APIWorkflow[]]> {
  const groups = new Map<string, APIWorkflow[]>()
  for (const item of items) {
    const reason = attentionLabel(item.attention_code) || stateLabel(item.state)
    const list = groups.get(reason) ?? []
    list.push(item)
    groups.set(reason, list)
  }
  return [...groups.entries()].sort((a, b) => b[1].length - a[1].length)
}
