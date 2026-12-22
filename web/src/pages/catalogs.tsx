import { useMutation, useQuery } from "@tanstack/react-query"
import { ChevronDown, Clapperboard } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"
import { buildCatalog, loadCatalogRow, loadCatalogs, type CatalogProfile, type CatalogRow } from "@/api/client"
import { Poster, sizedArtwork } from "@/components/poster"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, cx, Dialog, Empty, ErrorBox, ListSkeleton, PageHeader, SearchField } from "@/components/ui"
import { pluralize } from "@/format"
import { catalogFailureText, catalogLabel, errorMessage } from "@/i18n"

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

/** Says in plain words why a catalog is empty or no longer renewed, and what to do. */
function BuildProblem({ profile: p }: { profile: CatalogProfile }) {
  const box = "border-b border-line px-5 py-4 text-sm leading-relaxed sm:px-6"
  if (p.missing_tmdb) {
    return (
      <div role="alert" className={cx(box, "bg-warn-soft text-warn")}>
        {p.snapshot_at ? "Rækkerne bliver ikke fornyet" : "Rækkerne er tomme"}, fordi Media Manager mangler en TMDB-nøgle. Den er gratis.{" "}
        <Link to="/indstillinger/forbindelser" className="font-semibold underline">Tilføj TMDB under Forbindelser</Link>, så bygges kataloget med det samme.
      </div>
    )
  }
  if (p.running || p.outcome !== "failed") return null
  return (
    <div role="alert" className={cx(box, "bg-bad-soft text-bad")}>
      Det seneste byggeri mislykkedes. {catalogFailureText(p.log) || "Byggeloggen nederst viser hvorfor."}{" "}
      {p.snapshot_at ? "Nuvio og Stremio viser stadig det forrige katalog." : "Rækkerne er tomme, til et byggeri lykkes."}
    </div>
  )
}

function RowTitles({ profile, row }: { profile: CatalogProfile; row: CatalogRow }) {
  const query = useQuery({
    queryKey: ["catalog-row", profile.profile, row.id, profile.snapshot_at],
    queryFn: ({ signal }) => loadCatalogRow(profile.profile, row.id, signal),
    staleTime: 5 * 60_000,
    enabled: row.title_count > 0 && !row.titles.length,
  })
  if (query.error) return <div className="px-5 pb-4 sm:px-6"><ErrorBox error={query.error} retry={() => void query.refetch()} /></div>
  if (query.isLoading) return <div className="px-5 pb-4 sm:px-6"><ListSkeleton rows={2} /></div>
  const titles = query.data?.titles ?? row.titles
  if (!titles.length) return <p className="px-5 pb-4 text-sm text-text-2 sm:px-6">Ingen titler i rækken.</p>
  return (
    <div className="px-5 pb-5 sm:px-6">
      <ul className="grid grid-cols-[repeat(auto-fill,minmax(5.5rem,1fr))] gap-x-3.5 gap-y-4">
        {titles.map((title, i) => (
          <li key={i} className="min-w-0">
            <Poster src={sizedArtwork(title.poster, "w185")} title={title.name} compact />
            <strong className="mt-1.5 line-clamp-2 block break-words text-xs font-semibold leading-snug">{title.name}</strong>
            <span className="text-[11px] text-text-3">{title.year || "År ukendt"}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function CatalogRows({ profile, filter }: { profile: CatalogProfile; filter: string }) {
  const [expanded, setExpanded] = useState("")
  const needle = filter.trim().toLocaleLowerCase("da-DK")
  const rows = profile.rows.filter((row) => `${row.library} ${row.name}`.toLocaleLowerCase("da-DK").includes(needle))
  if (!rows.length) return <Empty title="Ingen rækker matcher søgningen" />
  return (
    <div className="flex flex-col">
      {rows.map((row) => {
        const count = row.title_count ?? row.titles.length
        const isOpen = expanded === row.id
        return (
          <div key={row.id} className="border-t border-line first:border-t-0">
            <button
              type="button"
              aria-expanded={isOpen}
              onClick={() => setExpanded(isOpen ? "" : row.id)}
              className="flex min-h-11 w-full flex-wrap items-center justify-between gap-3 px-5 py-3 text-left transition-colors hover:bg-surface-2 sm:px-6"
            >
              <span className="min-w-0">
                <small className="block text-[11px] tracking-[0.02em] text-text-3">{row.library}</small>
                <strong className="block break-words text-[13.5px] font-semibold">{row.name}</strong>
              </span>
              <span className="flex shrink-0 items-center gap-2.5 text-xs text-text-2">
                <span className="tabular">{count} {count === 1 ? "titel" : "titler"}</span>
                {row.failing ? <Badge tone="bad">Fejler</Badge> : null}
                {profile.snapshot_at && !count ? <Badge tone="warn">Tom række</Badge> : null}
                <ChevronDown aria-hidden className={cx("size-4 shrink-0 text-text-3 transition-transform", isOpen && "rotate-180")} />
              </span>
            </button>
            {profile.shrunk[row.id] ? (
              <p className="px-5 pb-2.5 text-xs text-warn sm:px-6">Færre titler ved seneste byggeri · {profile.shrunk[row.id]}</p>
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
      <PageHeader title="Kataloger" description="Katalogrækker i Stremio og Nuvio. Alle tider vises i dansk tid." actions={query.data?.length !== 0 ? <div className="flex flex-wrap items-center gap-3"><Link to="/kataloger/studie" className="inline-flex min-h-10 items-center rounded-lg bg-text px-3.5 text-sm font-semibold text-bg hover:opacity-90">Ret rækker i Katalogstudie</Link><Link to="/kataloger/samlinger" className="inline-flex min-h-10 items-center rounded-lg border border-line bg-surface px-3.5 text-sm font-medium hover:bg-surface-2">Samlinger og billeder</Link><SearchField label="Søg i katalogrækker" placeholder="Række eller bibliotek" value={filter} onChange={setFilter} /></div> : undefined} />
      {query.isPending ? <Card><ListSkeleton rows={6} /></Card> : null}
      {query.error ? <ErrorBox error={query.error} retry={() => void query.refetch()} /> : null}
      {build.error ? <div className="mb-4"><ErrorBox error={build.error} /></div> : null}
      {!query.isPending && !query.error && query.data?.length === 0 ? (
        <Card><Empty title="Ingen kataloger endnu" icon={<Clapperboard className="size-8" />}>Når Nuvio/Stremio-tilføjelsen er slået til, vises katalogrækkerne her.</Empty></Card>
      ) : null}
      <div className="space-y-5">
        {query.data?.map((p) => {
          const libraryText = Array.from(new Set(p.rows.map((row) => row.library))).filter(Boolean).join(" · ")
          const statusLabel = p.running ? "Byggeri i gang" : p.outcome ? catalogLabel(p.outcome) : "Klar"
          return (
            <Card key={p.profile}>
              <div className="flex flex-wrap items-start justify-between gap-4 px-5 pb-4 pt-5 sm:px-6">
                <div className="min-w-0 flex-1 basis-56">
                  <h2 className="text-base font-semibold tracking-tight">{catalogLabel(p.profile)}</h2>
                  <p className="mt-0.5 text-sm text-text-2">{[libraryText, pluralize(p.rows.length, "række", "rækker")].filter(Boolean).join(" · ")}</p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Badge tone={outcomeTone(p)}>{statusLabel}</Badge>
                  <Button className="min-h-10 px-3.5 text-sm" busy={p.running || (build.isPending && build.variables === p.profile)} disabled={busy || !p.next_night || p.missing_tmdb} onClick={() => setConfirm(p.profile)}>Byg nu</Button>
                </div>
              </div>
              <dl className="grid grid-cols-2 gap-x-4 gap-y-3.5 border-b border-line px-5 py-4 sm:grid-cols-4 sm:px-6 sm:py-[18px]">
                {([
                  ["Aktivt katalog", p.snapshot_at ? date(p.snapshot_at) : "Intet byggetidspunkt registreret"],
                  ["Næste natbyggeri", p.next_night ? date(p.next_night) : "Slået fra"],
                  ["Seneste forsøg", p.last_attempt ? date(p.last_attempt) + " · " + (p.running ? "Byggeri i gang" : catalogLabel(p.outcome)) : p.running ? "Byggeri i gang" : "Intet forsøg registreret"],
                  ["MDBList-nøgle", p.mdblist ? "Sat" : p.profile === "kids" ? "Ikke tilføjet (valgfri) · børnerækkerne bruger kun TMDB’s aldersmærker" : "Ikke tilføjet (valgfri)"],
                ] as Array<[string, string]>).map(([label, value]) => (
                  <div key={label} className="min-w-0">
                    <dt className="text-[10.5px] font-semibold uppercase tracking-[0.08em] text-text-3">{label}</dt>
                    <dd className="mt-1 break-words text-[13px] font-medium">{value}</dd>
                  </div>
                ))}
              </dl>
              <BuildProblem profile={p} />
              {p.rows.length ? <CatalogRows profile={p} filter={filter} /> : <Empty title="Ingen katalogrækker" />}
              <details className="group border-t border-line">
                <summary className="flex min-h-10 cursor-pointer list-none items-center justify-between gap-2.5 px-5 py-3 text-sm font-medium text-text-2 hover:text-text sm:px-6 [&::-webkit-details-marker]:hidden">
                  <span>Byggelog · seneste 50 linjer</span>
                  <ChevronDown aria-hidden className="size-4 shrink-0 text-text-3 transition-transform group-open:rotate-180" />
                </summary>
                <div className="px-5 pb-5 pt-0.5 sm:px-6">
                  <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-xl bg-surface-2 px-4 py-3.5 font-mono text-[11px] leading-relaxed text-text-2">{p.log.join("\n") || "Ingen log endnu."}</pre>
                </div>
              </details>
            </Card>
          )
        })}
      </div>
      <Dialog open={!!confirm} onClose={() => setConfirm("")} title="Byg kataloget nu?" footer={<><Button onClick={() => setConfirm("")}>Annuller</Button><Button variant="primary" disabled={busy} onClick={() => { build.mutate(confirm); setConfirm("") }}>Start byggeri</Button></>}>
        {confirm ? <>Start det natlige katalogbyggeri for {catalogLabel(confirm).toLocaleLowerCase("da-DK")}en.</> : null}
      </Dialog>
    </>
  )
}
