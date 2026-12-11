import { useMutation, useQuery } from "@tanstack/react-query"
import { useState } from "react"
import { buildCatalog, loadCatalogs, type CatalogProfile } from "@/api/client"
import { Poster, sizedArtwork } from "@/components/poster"
import { Badge, Button, Card, CardHeader, Dialog, Empty, ErrorBox, KeyValue, ListSkeleton, PageHeader } from "@/components/ui"
import { catalogLabel } from "@/i18n"

const dk = new Intl.DateTimeFormat("da-DK", { dateStyle: "medium", timeStyle: "short", timeZone: "Europe/Copenhagen" })
function date(value: string) {
  const ms = Date.parse(value)
  return Number.isFinite(ms) ? dk.format(ms) : "Ukendt"
}

function CatalogRows({ profile }: { profile: CatalogProfile }) {
  const [expanded, setExpanded] = useState("")
  return <div className="divide-y divide-line">{profile.rows.map(row => (
    <div key={row.id} className="px-5 py-2">
      <button type="button" aria-expanded={expanded === row.id} onClick={() => setExpanded(expanded === row.id ? "" : row.id)} className="flex w-full flex-wrap items-center justify-between gap-2 py-2 text-left">
        <span><span className="block text-xs text-text-2">{row.library}</span><strong>{row.name}</strong></span>
        <span>{row.titles.length} titler {profile.snapshot_at && !row.titles.length && <Badge tone="warn">Tom række</Badge>}</span>
      </button>
      {profile.shrunk[row.id] && <p className="text-sm text-warn">Færre titler ved seneste byggeri · {profile.shrunk[row.id]}</p>}
      {expanded === row.id && (row.titles.length ? <ul className="grid grid-cols-3 gap-3 py-3 sm:grid-cols-5 lg:grid-cols-8">
        {row.titles.map((title, i) => <li key={i}><Poster src={sizedArtwork(title.poster, "w185")} title={title.name} compact /><strong className="block break-words text-sm">{title.name}</strong><span className="text-xs text-text-2">{title.year || "År ukendt"}</span></li>)}
      </ul> : <p className="pb-2 text-text-2">Ingen titler i rækken.</p>)}
    </div>
  ))}</div>
}

export function CatalogsPage() {
  const [confirm, setConfirm] = useState("")
  const query = useQuery({ queryKey: ["catalogs"], queryFn: ({ signal }) => loadCatalogs(signal), refetchInterval: q => q.state.data?.some(p => p.running) ? 5000 : 30000 })
  const build = useMutation({ mutationFn: buildCatalog, onSettled: () => query.refetch() })
  const busy = query.data?.some(p => p.running) || build.isPending
  return <>
    <PageHeader title="Kataloger" description="Katalogrækker i Stremio og Nuvio. Alle tider vises i dansk tid." />
    {query.isPending && <ListSkeleton />}
    {query.error && <ErrorBox error={query.error} retry={() => void query.refetch()} />}
    {build.error && <ErrorBox error={build.error} />}
    {query.data?.map(p => <Card key={p.profile} className="mb-5">
      <CardHeader title={catalogLabel(p.profile)} action={<Button disabled={busy || !p.next_night} onClick={() => setConfirm(p.profile)}>Byg nu</Button>} />
      <div className="border-b border-line p-5"><KeyValue items={[
        ["Aktivt katalog", p.snapshot_at ? date(p.snapshot_at) : "Intet byggetidspunkt registreret"],
        ["Seneste forsøg", p.last_attempt ? date(p.last_attempt) + " · " + (p.running ? "Byggeri i gang" : catalogLabel(p.outcome)) : p.running ? "Byggeri i gang" : "Intet forsøg registreret"],
        ["Næste natbyggeri", p.next_night ? date(p.next_night) : "Slået fra"],
        ["MDBList-nøgle", p.mdblist ? "Sat" : p.profile === "kids" ? "Mangler · børnerækkerne bruger kun TMDB’s aldersmærker" : "Mangler"],
      ]} /></div>
      {p.rows.length ? <CatalogRows profile={p} /> : <Empty title="Ingen katalogrækker" />}
      <details className="border-t border-line p-5"><summary className="cursor-pointer">Byggelog · seneste 50 linjer</summary><pre className="mt-3 whitespace-pre-wrap break-all text-xs">{p.log.join("\n") || "Ingen log endnu."}</pre></details>
    </Card>)}
    <Dialog open={!!confirm} onClose={() => setConfirm("")} title="Byg kataloget nu?" footer={<><Button onClick={() => setConfirm("")}>Annuller</Button><Button variant="primary" disabled={busy} onClick={() => { build.mutate(confirm); setConfirm("") }}>Start byggeri</Button></>}>
      {confirm && <>Start det natlige katalogbyggeri for {catalogLabel(confirm).toLocaleLowerCase("da-DK")}en.</>}
    </Dialog>
  </>
}
