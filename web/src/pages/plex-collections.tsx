import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Trash2, X } from "lucide-react"
import { useDeferredValue, useState } from "react"
import { Link } from "react-router"

import { createCollection, deleteCollection, loadCollections, searchCatalogMedia, type APIMedia } from "@/api/client"
import { useToast } from "@/components/toast"
import { Button, Card, CardHeader, Dialog, Empty, ErrorBox, ListSkeleton, PageHeader, SearchField } from "@/components/ui"
import { formatRelative, pluralize } from "@/format"
import { errorMessage } from "@/i18n"
import { titleHref } from "@/lib/links"

function NewCollection() {
  const toast = useToast()
  const client = useQueryClient()
  const [name, setName] = useState("")
  const [description, setDescription] = useState("")
  const [input, setInput] = useState("")
  const query = useDeferredValue(input.trim())
  const [members, setMembers] = useState<APIMedia[]>([])
  const results = useQuery({ queryKey: ["media-search", query], queryFn: ({ signal }) => searchCatalogMedia(query, 8, signal), enabled: query.length >= 2 })
  const create = useMutation({
    mutationFn: () => createCollection({ name: name.trim(), description: description.trim(), media_ids: members.map((media) => media.id) }),
    onSuccess: (collection) => {
      toast("good", `Samlingen ${collection.name} er oprettet.`)
      setName(""); setDescription(""); setMembers([]); setInput("")
      void client.invalidateQueries({ queryKey: ["plex-collections"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  return (
    <Card>
      <CardHeader title="Ny samling" description="Saml titler fra biblioteket under ét navn." />
      <div className="space-y-4 px-5 pb-5 sm:px-6">
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="text-sm font-medium">Navn<input value={name} onChange={(event) => setName(event.target.value)} maxLength={120} className="mt-1.5 h-10 w-full rounded-lg border border-line bg-surface px-3 text-sm" /></label>
          <label className="text-sm font-medium">Beskrivelse (valgfri)<input value={description} onChange={(event) => setDescription(event.target.value)} maxLength={500} className="mt-1.5 h-10 w-full rounded-lg border border-line bg-surface px-3 text-sm" /></label>
        </div>
        <SearchField value={input} onChange={setInput} label="Find titler til samlingen" placeholder="Søg i biblioteket" />
        {query.length >= 2 ? (
          <ul className="divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface" aria-label="Søgeresultater">
            {(results.data ?? []).map((media) => (
              <li key={media.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-2 text-sm">
                <span className="min-w-0 break-words">{media.title}{media.year ? ` (${media.year})` : ""}</span>
                <Button className="h-10 text-xs" disabled={members.some((member) => member.id === media.id)} onClick={() => setMembers([...members, media])}>Tilføj {media.title}</Button>
              </li>
            ))}
            {results.data && results.data.length === 0 ? <li className="px-4 py-2.5 text-sm text-text-2">Ingen titler fundet.</li> : null}
          </ul>
        ) : null}
        {members.length > 0 ? (
          <ul className="flex flex-wrap gap-2" aria-label="Titler i samlingen">
            {members.map((media) => (
              <li key={media.id} className="inline-flex items-center gap-1 rounded-full border border-line bg-surface-2 pl-3 text-xs">
                {media.title}
                <button type="button" aria-label={`Fjern ${media.title}`} onClick={() => setMembers(members.filter((member) => member.id !== media.id))} className="inline-flex size-10 items-center justify-center rounded-full hover:bg-surface"><X className="size-3.5" /></button>
              </li>
            ))}
          </ul>
        ) : null}
        <Button variant="primary" busy={create.isPending} disabled={!name.trim() || members.length === 0} onClick={() => create.mutate()}>Opret samling</Button>
      </div>
    </Card>
  )
}

export function PlexCollectionsPage() {
  const toast = useToast()
  const client = useQueryClient()
  const collections = useQuery({ queryKey: ["plex-collections"], queryFn: ({ signal }) => loadCollections(signal) })
  const [removing, setRemoving] = useState<{ id: string; name: string } | null>(null)
  const remove = useMutation({
    mutationFn: (id: string) => deleteCollection(id),
    onSuccess: () => {
      toast("good", "Samlingen er slettet. Titlerne er der stadig.")
      setRemoving(null)
      void client.invalidateQueries({ queryKey: ["plex-collections"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  return (
    <div className="space-y-6">
      <PageHeader title="Titelsamlinger" description="Grupper af titler i Media Managers bibliotek, fx en filmserie. Samlingerne gemmes i Media Manager; at slette en samling sletter ikke titlerne." />
      <NewCollection />
      {collections.error ? <ErrorBox error={collections.error} retry={() => collections.refetch()} /> : null}
      {collections.isPending ? <Card><ListSkeleton rows={3} /></Card> : null}
      {collections.data && collections.data.length === 0 ? <Card><Empty title="Ingen samlinger endnu" /></Card> : null}
      <div className="space-y-5">
        {(collections.data ?? []).map((collection) => (
          <Card key={collection.id}>
            <CardHeader
              title={collection.name}
              description={`${collection.description ? `${collection.description} · ` : ""}${pluralize(collection.members.length, "titel", "titler")} · ændret ${formatRelative(collection.updated_at)}`}
              action={<Button variant="ghost-danger" className="h-10 px-2.5 text-xs" onClick={() => setRemoving({ id: collection.id, name: collection.name })} aria-label={`Slet samlingen ${collection.name}`}><Trash2 aria-hidden className="size-3.5" />Slet</Button>}
            />
            <ul className="flex flex-wrap gap-2 px-5 pb-5 sm:px-6">
              {collection.members.map((media) => <li key={media.id}><Link to={titleHref(media.id)} className="inline-flex min-h-10 min-w-10 items-center justify-center rounded-full border border-line bg-surface-2 px-3 text-xs hover:underline">{media.title}{media.year ? ` (${media.year})` : ""}</Link></li>)}
            </ul>
          </Card>
        ))}
      </div>
      <Dialog
        open={removing !== null}
        onClose={() => { if (!remove.isPending) setRemoving(null) }}
        title={removing ? `Slet samlingen ${removing.name}?` : "Slet samling"}
        footer={<>
          <Button variant="ghost" disabled={remove.isPending} onClick={() => setRemoving(null)}>Fortryd</Button>
          <Button variant="danger" busy={remove.isPending} onClick={() => removing && remove.mutate(removing.id)}>Slet samling</Button>
        </>}
      >
        <p className="text-sm text-text-2">Kun samlingen slettes. Titlerne og deres filer bliver i biblioteket.</p>
      </Dialog>
    </div>
  )
}
