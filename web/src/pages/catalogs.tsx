import { useMutation, useQuery } from "@tanstack/react-query"
import { ChevronDown, Clapperboard } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"
import { buildCatalog, loadCatalogRow, loadCatalogs, type CatalogProfile, type CatalogRow } from "@/api/client"
import { Poster, sizedArtwork } from "@/components/poster"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader, cx, Dialog, Empty, ErrorBox, KeyValue, ListSkeleton, PageHeader, SearchField } from "@/components/ui"
import { catalogLabel, errorMessage } from "@/i18n"

const dk = new Intl.DateTimeFormat("da-DK", { dateStyle: "medium", timeStyle: "short", timeZone: "Europe/Copenhagen" })
function date(value: string) {
  const ms = Date.parse(value)
  return Number.isFinite(ms) ? dk.format(ms) : "Ukendt"
}

function outcomeTone(p: CatalogProfile): "info" | "good" | "warn" | "bad" | "neutral" {
  if (p.running) return "info"
  if (!p.outcome) return "neutral"
  const lower = p.outcome.toLowerCase()
  if (lower === "installed" || lower === "unchanged" || lower.includes("ok") || lower.includes("success") || lower.includes("updated") || lower.includes("complete")) return "good"
  if (lower.includes("fail") || lower.includes("error")) return "bad"
  return "warn"
}

function RowTitles({ profile, row }: { profile: CatalogProfile; row: CatalogRow }) {
  const query = useQuery({
    queryKey: ["catalog-row", profile.profile, row.id, profile.snapshot_at],
    queryFn: ({ signal }) => loadCatalogRow(profile.profile, row.id, signal),
    staleTime: 5 * 60_000,
    enabled: row.title_count > 0 && !row.titles.length,
  })
  if (query.error) return <ErrorBox error={query.error} retry={() => void query.refetch()} />
  if (query.isLoading) return <ListSkeleton rows={2} />
  const titles = query.data?.titles ?? row.titles
  if (!titles.length) return <p className="border-t border-line/60 px-5 py-3 text-sm text-text-2">Ingen titler i rækken.</p>
  return (
    <ul className="grid grid-cols-3 gap-3.5 border-t border-line/60 bg-surface-2/40 px-5 py-4 sm:grid-cols-5 lg:grid-cols-8">
      {titles.map((title, i) => (
        <li key={i}>
          <Poster src={sizedArtwork(title.poster, "w185")} title={title.name} compact />
          <strong className="mt-1.5 line-clamp-2 block break-words text-xs font-semibold leading-snug">{title.name}</strong>
          <span className="text-[11px] text-text-3">{title.year || "År ukendt"}</span>
        </li>
      ))}
    </ul>
  )
}

function CatalogRows({ profile, filter }: { profile: CatalogProfile; filter: string }) {
  const [expanded, setExpanded] = useState("")
  const needle = filter.trim().toLocaleLowerCase("da-DK")
  const rows = profile.rows.filter((row) => `${row.library} ${row.name}`.toLocaleLowerCase("da-DK").includes(needle))
  if (!rows.length) return <Empty title="Ingen rækker matcher søgningen" />
  return (
    <div className="divide-y divide-line">
      {rows.map((row) => {
        const count = row.title_count ?? row.titles.length
        const isOpen = expanded === row.id
        return (
          <div key={row.id}>
            <button
              type="button"
              aria-expanded={isOpen}
              onClick={() => setExpanded(isOpen ? "" : row.id)}
              className="flex min-h-11 w-full flex-wrap items-center justify-between gap-2 px-5 py-3 text-left transition-colors hover:bg-surface-2"
            >
              <span className="min-w-0">
                <span className="block text-xs text-text-3">{row.library}</span>
                <strong className="font-semibold">{row.name}</strong>
              </span>
              <span className="flex items-center gap-2 text-sm text-text-2">
                <span className="tabular">{count} {count === 1 ? "titel" : "titler"}</span>
                {profile.snapshot_at && !count ? <Badge tone="warn">Tom række</Badge> : null}
                <ChevronDown aria-hidden className={cx("size-4 shrink-0 text-text-3 transition-transform", isOpen && "rotate-180")} />
              </span>
            </button>
            {profile.shrunk[row.id] ? (
              <p className="px-5 pb-2.5 text-xs text-warn">Færre titler ved seneste byggeri · {profile.shrunk[row.id]}</p>
            ) : null}
            {isOpen ? <RowTitles profile={profile} row={row} /> : null}
          </div>
        )
      })}
    </div>
  )
}

export function CatalogsPage() {
  const [filter, setFilter] = useState("")
  const [confirm, setConfirm] = useState("")
  const toast = useToast()
  const query = useQuery({ queryKey: ["catalogs"], queryFn: ({ signal }) => loadCatalogs(signal), refetchInterval: (q) => (q.state.data?.some((p) => p.running) ? 5000 : 30000) })
  const build = useMutation({
    mutationFn: buildCatalog,
    onSuccess: () => toast("good", "Katalogbyggeri er sat i gang."),
    onError: (err) => toast("bad", errorMessage(err)),
    onSettled: () => void query.refetch(),
  })
  const busy = query.data?.some((p) => p.running) || build.isPending
  return (
    <>
      <PageHeader title="Kataloger" description="Katalogrækker i Stremio og Nuvio. Alle tider vises i dansk tid." actions={<div className="flex flex-wrap items-center gap-3"><Link to="/kataloger/studie" className="inline-flex min-h-10 items-center rounded-lg bg-text px-3.5 text-sm font-semibold text-bg hover:opacity-90">Ret rækker i Katalogstudie</Link><Link to="/kataloger/samlinger" className="inline-flex min-h-10 items-center rounded-lg border border-line bg-surface px-3.5 text-sm font-medium hover:bg-surface-2">Samlinger og billeder</Link><SearchField label="Søg i katalogrækker" placeholder="Række eller bibliotek" value={filter} onChange={setFilter} /></div>} />
      {query.isPending ? <Card><ListSkeleton rows={6} /></Card> : null}
      {query.error ? <ErrorBox error={query.error} retry={() => void query.refetch()} /> : null}
      {build.error ? <div className="mb-4"><ErrorBox error={build.error} /></div> : null}
      {!query.isPending && !query.error && query.data?.length === 0 ? (
        <Card><Empty title="Ingen kataloger endnu" icon={<Clapperboard className="size-8" />}>Når Nuvio/Stremio-tilføjelsen er slået til, vises katalogrækkerne her.</Empty></Card>
      ) : null}
      {query.data?.map((p) => (
        <Card key={p.profile} className="mb-5">
          <CardHeader
            title={catalogLabel(p.profile)}
            action={(
              <div className="flex flex-wrap items-center gap-2">
                {p.running || p.outcome ? (
                  <Badge tone={outcomeTone(p)}>{p.running ? "Byggeri i gang" : catalogLabel(p.outcome)}</Badge>
                ) : null}
                <Button busy={p.running || (build.isPending && build.variables === p.profile)} disabled={busy || !p.next_night} onClick={() => setConfirm(p.profile)}>Byg nu</Button>
              </div>
            )}
          />
          <div className="border-b border-line p-5">
            <KeyValue items={[
              ["Aktivt katalog", p.snapshot_at ? date(p.snapshot_at) : "Intet byggetidspunkt registreret"],
              ["Seneste forsøg", p.last_attempt ? date(p.last_attempt) + " · " + (p.running ? "Byggeri i gang" : catalogLabel(p.outcome)) : p.running ? "Byggeri i gang" : "Intet forsøg registreret"],
              ["Næste natbyggeri", p.next_night ? date(p.next_night) : "Slået fra"],
              ["MDBList-nøgle", p.mdblist ? "Sat" : p.profile === "kids" ? "Mangler · børnerækkerne bruger kun TMDB’s aldersmærker" : "Mangler"],
            ]} />
          </div>
          {p.rows.length ? <CatalogRows profile={p} filter={filter} /> : <Empty title="Ingen katalogrækker" />}
          <details className="border-t border-line px-5 py-3.5">
            <summary className="min-h-10 cursor-pointer py-2.5 text-sm font-medium text-text-2 hover:text-text">Byggelog · seneste 50 linjer</summary>
            <pre className="mt-3 max-h-72 overflow-y-auto whitespace-pre-wrap break-all rounded-xl bg-surface-2 p-3.5 font-mono text-xs text-text-2">{p.log.join("\n") || "Ingen log endnu."}</pre>
          </details>
        </Card>
      ))}
      <Dialog open={!!confirm} onClose={() => setConfirm("")} title="Byg kataloget nu?" footer={<><Button onClick={() => setConfirm("")}>Annuller</Button><Button variant="primary" disabled={busy} onClick={() => { build.mutate(confirm); setConfirm("") }}>Start byggeri</Button></>}>
        {confirm ? <>Start det natlige katalogbyggeri for {catalogLabel(confirm).toLocaleLowerCase("da-DK")}en.</> : null}
      </Dialog>
    </>
  )
}
