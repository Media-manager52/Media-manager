import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { ImagePlus, Trash2 } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import { loadNuvioCollections, removeTileArt, setTileHero, uploadTileArt, type NuvioTile } from "@/api/client"
import { NuvioProfilesCard } from "@/components/nuvio-profiles"
import { useToast } from "@/components/toast"
import { Button, Card, CardHeader, ErrorBox, ListSkeleton, PageHeader, Segmented } from "@/components/ui"
import { pluralize } from "@/format"
import { errorMessage } from "@/i18n"
import { useKidsProfile } from "@/lib/kids-profile"

function TileEditor({ profile, tile }: { profile: string; tile: NuvioTile }) {
  const toast = useToast()
  const client = useQueryClient()
  const [hero, setHero] = useState(tile.hero ?? "")
  const done = (message: string) => {
    toast("good", message)
    void client.invalidateQueries({ queryKey: ["nuvio-collections", profile] })
  }
  const upload = useMutation({
    mutationFn: ({ kind, file }: { kind: "cover" | "logo"; file: File }) => uploadTileArt(profile, tile.id, kind, file),
    onSuccess: (_, { kind }) => done(kind === "cover" ? `${tile.title} har fået sit eget billede.` : `${tile.title} har fået sit eget logo.`),
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const remove = useMutation({
    mutationFn: (kind: "cover" | "logo") => removeTileArt(profile, tile.id, kind),
    onSuccess: (_, kind) => done(kind === "cover" ? "Det automatiske billede bruges igen." : "Logoet er fjernet."),
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const saveHero = useMutation({
    mutationFn: () => setTileHero(profile, tile.id, hero.trim()),
    onSuccess: () => done(hero.trim() ? "Baggrunden er gemt." : "Baggrunden er fjernet."),
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const picker = (kind: "cover" | "logo") => (
    <label className="inline-flex min-h-10 cursor-pointer items-center gap-1.5 rounded-lg border border-line bg-surface px-3 text-xs font-medium hover:bg-surface-2">
      <ImagePlus aria-hidden className="size-3.5" />
      {kind === "cover" ? "Nyt billede (JPEG)" : "Nyt logo (PNG)"}
      <input
        type="file"
        accept={kind === "cover" ? "image/jpeg" : "image/png"}
        className="sr-only"
        aria-label={`${kind === "cover" ? "Nyt billede" : "Nyt logo"} til ${tile.title}`}
        onChange={(event) => { const file = event.target.files?.[0]; if (file) upload.mutate({ kind, file }); event.target.value = "" }}
      />
    </label>
  )
  return (
    <li className="space-y-2.5 rounded-2xl border border-line bg-surface p-3 shadow-card">
      <div className="relative aspect-video overflow-hidden rounded-xl border border-line bg-surface-2">
        {tile.cover ? <img src={tile.cover} alt="" className="size-full object-cover" /> : <span className="flex size-full items-center justify-center text-4xl" aria-hidden>{tile.emoji}</span>}
        {!tile.own_cover ? <span className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/80 to-transparent px-3 pb-2 pt-6 text-sm font-semibold text-white">{tile.title}</span> : null}
        {tile.logo ? <img src={tile.logo} alt="" className="absolute right-2 top-2 h-8 max-w-[40%] object-contain drop-shadow" /> : null}
      </div>
      <div className="text-sm font-medium">{tile.title} <span className="font-normal text-text-3">· {pluralize(tile.rows, "række", "rækker")}{tile.own_cover ? " · eget billede" : ""}</span></div>
      <div className="flex flex-wrap gap-1.5">
        {picker("cover")}
        {tile.own_cover ? <Button variant="ghost-danger" className="h-10 px-2.5 text-xs" onClick={() => remove.mutate("cover")} aria-label={`Fjern eget billede fra ${tile.title}`}><Trash2 aria-hidden className="size-3.5" />Billede</Button> : null}
        {picker("logo")}
        {tile.own_logo ? <Button variant="ghost-danger" className="h-10 px-2.5 text-xs" onClick={() => remove.mutate("logo")} aria-label={`Fjern logo fra ${tile.title}`}><Trash2 aria-hidden className="size-3.5" />Logo</Button> : null}
      </div>
      <div className="flex gap-1.5">
        <input value={hero} onChange={(event) => setHero(event.target.value)} placeholder="Baggrund: https://…" aria-label={`Baggrund bag ${tile.title}`} className="h-10 min-w-0 flex-1 rounded-lg border border-line bg-surface px-2.5 text-xs" />
        <Button className="h-10 px-3 text-xs" busy={saveHero.isPending} disabled={hero.trim() === (tile.hero ?? "")} onClick={() => saveHero.mutate()}>Gem</Button>
      </div>
    </li>
  )
}

export function CollectionsEditorPage() {
  const [choice, setChoice] = useState("main")
  const kids = useKidsProfile()
  const profile = kids ? choice : "main"
  const collections = useQuery({ queryKey: ["nuvio-collections", profile], queryFn: ({ signal }) => loadNuvioCollections(profile, signal) })
  return (
    <div className="space-y-6">
      <PageHeader
        title="Samlinger"
        description="Fliserne i Nuvio. Giv en flise sit eget billede (JPEG, 16:9, fx 1280 × 720) eller logo (PNG med gennemsigtig baggrund). Nuvio henter nye billeder inden for et døgn."
        actions={<Link to="/kataloger" className="inline-flex min-h-10 items-center text-sm font-medium text-accent-strong hover:underline">Tilbage til Kataloger</Link>}
      />
      <NuvioProfilesCard />
      {kids ? <Segmented label="Profil" value={profile} onChange={setChoice} options={[{ value: "main", label: "Voksen" }, { value: "kids", label: "Børn og Unge" }]} /> : null}
      {collections.error ? <ErrorBox error={collections.error} retry={() => collections.refetch()} /> : null}
      {collections.isPending ? <Card><ListSkeleton rows={4} /></Card> : null}
      <div className="space-y-5">
        {(collections.data ?? []).map((collection) => (
          <Card key={collection.id}>
            <CardHeader title={collection.title} description={pluralize(collection.folders.length, "flise", "fliser")} />
            <ul className="grid gap-4 px-5 pb-5 sm:grid-cols-2 xl:grid-cols-3">
              {collection.folders.map((tile) => <TileEditor key={tile.id} profile={profile} tile={tile} />)}
            </ul>
          </Card>
        ))}
      </div>
    </div>
  )
}
