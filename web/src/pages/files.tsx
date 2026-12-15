import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { useMemo, useState } from "react"
import { Link } from "react-router"

import { loadManagedFiles, loadWanted } from "@/api/client"
import { Badge, Button, Card, ErrorBox, ListSkeleton, PageHeader, Segmented } from "@/components/ui"
import { formatBytes, formatDate, formatRelative } from "@/format"
import { stateLabel, translateDetail } from "@/i18n"
import { fileDate, sortFiles, totalSizeBytes, type FileSort, type SortDirection } from "@/lib/file-sort"
import { describeVariant, titleHref, workflowHref } from "@/lib/links"

function Pager({ offset, hasMore, onChange }: { offset: number; hasMore: boolean; onChange: (offset: number) => void }) {
  if (offset === 0 && !hasMore) return null
  return (
    <div className="flex items-center justify-between gap-3 px-5 py-3 text-sm">
      <Button variant="ghost" disabled={offset === 0} onClick={() => onChange(Math.max(0, offset - 100))}>Forrige</Button>
      <span className="text-text-2">{offset + 1}–{offset + 100}</span>
      <Button variant="ghost" disabled={!hasMore} onClick={() => onChange(offset + 100)}>Næste</Button>
    </div>
  )
}

function FilesList() {
  const [offset, setOffset] = useState(0)
  const [sort, setSort] = useState<FileSort>("date")
  const [direction, setDirection] = useState<SortDirection>("desc")
  const files = useQuery({ queryKey: ["files", offset], queryFn: ({ signal }) => loadManagedFiles(offset, signal), placeholderData: keepPreviousData })
  const items = useMemo(() => (files.data ? sortFiles(files.data.items, sort, direction) : []), [files.data, sort, direction])
  if (files.error) return <ErrorBox error={files.error} retry={() => files.refetch()} />
  if (!files.data) return <Card><ListSkeleton rows={8} /></Card>
  const changeSort = (next: FileSort) => {
    setSort(next)
    setDirection(next === "name" ? "asc" : "desc")
  }
  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <Segmented label="Sortér efter" value={sort} onChange={changeSort} options={[{ value: "name", label: "Navn" }, { value: "size", label: "Størrelse" }, { value: "date", label: "Dato" }]} />
          <Button variant="ghost" aria-label="Sorteringsretning" onClick={() => setDirection((current) => (current === "asc" ? "desc" : "asc"))}>
            {direction === "asc" ? "Stigende" : "Faldende"}
          </Button>
        </div>
        <p className="text-sm text-text-2">Samlet størrelse for de viste filer: <span className="tabular font-medium text-text">{formatBytes(totalSizeBytes(items))}</span></p>
      </div>
      <ul className="divide-y divide-line" aria-label="Filer">
        {items.map((file) => (
          <li key={file.id} className="px-5 py-2.5 text-sm">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <Link to={titleHref(file.media_id)} className="inline-flex min-h-10 min-w-10 items-center font-medium hover:underline">{file.title}{file.year ? ` (${file.year})` : ""}</Link>
              <span className="flex gap-1.5">
                <Badge>{file.root_name}</Badge>
                <Badge tone={file.origin === "adoption" ? "info" : "neutral"}>{file.origin === "adoption" ? "Overtaget" : "Hentet"}</Badge>
                {file.plex_confirmed ? <Badge tone="good">I Plex</Badge> : null}
              </span>
            </div>
            <p className="mt-0.5 flex flex-wrap items-baseline justify-between gap-2 font-mono text-[11px] text-text-3">
              <span className="break-all">{file.destination_relative}</span>
              <span className="tabular font-sans text-xs">{formatBytes(file.source_size_bytes)} · {formatDate(fileDate(file))}</span>
            </p>
          </li>
        ))}
      </ul>
      <Pager offset={offset} hasMore={files.data.hasMore} onChange={setOffset} />
    </Card>
  )
}

function WantedList() {
  const [offset, setOffset] = useState(0)
  const wanted = useQuery({ queryKey: ["wanted", offset], queryFn: ({ signal }) => loadWanted(offset, signal), placeholderData: keepPreviousData })
  if (wanted.error) return <ErrorBox error={wanted.error} retry={() => wanted.refetch()} />
  if (!wanted.data) return <Card><ListSkeleton rows={8} /></Card>
  return (
    <Card>
      <ul className="divide-y divide-line" aria-label="Mangler">
        {wanted.data.items.map((item) => (
          <li key={item.workflow_id} className="px-5 py-2.5 text-sm">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <Link to={workflowHref({ id: item.workflow_id })} className="font-medium hover:underline">
                {item.title}{item.year ? ` (${item.year})` : ""}{item.variant ? ` · ${describeVariant({ variant: item.variant, media_kind: item.media_kind === "movie" ? "movie" : "series" })}` : ""}
              </Link>
              <span className="flex items-center gap-2 text-xs text-text-3">
                {item.owner_action_required ? <Badge tone="warn">Kræver dig</Badge> : null}
                <span>{stateLabel(item.current_state)} · {formatRelative(item.updated_at)}</span>
              </span>
            </div>
            {item.attention_detail ? <p className="mt-0.5 text-xs text-text-2">{translateDetail(item.attention_detail)}</p> : null}
          </li>
        ))}
      </ul>
      <Pager offset={offset} hasMore={wanted.data.hasMore} onChange={setOffset} />
    </Card>
  )
}

export function FilesPage() {
  const [tab, setTab] = useState<"files" | "wanted">("files")
  return (
    <div className="space-y-6">
      <PageHeader title="Filer" description="Alle filer Media Manager har lagt i Plex-biblioteket, og titler der stadig mangler." />
      <Segmented label="Vis" value={tab} onChange={setTab} options={[{ value: "files", label: "Filer" }, { value: "wanted", label: "Mangler stadig" }]} />
      {tab === "files" ? <FilesList /> : <WantedList />}
    </div>
  )
}
