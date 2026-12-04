import { useQuery } from "@tanstack/react-query"

import { loadStremioAddon } from "@/api/client"
import { useToast } from "@/components/toast"
import { Button, Card, CardHeader, Empty, ErrorBox } from "@/components/ui"
import { ListSkeleton } from "@/pages/overview"

/** stremio:// opens the address in the Stremio app instead of the browser. */
export function stremioAppLink(manifestURL: string): string {
  return manifestURL.replace(/^https?:\/\//, "stremio://")
}

function AddonLinks({ title, description, manifest, configure }: { title: string; description: string; manifest: string; configure?: string }) {
  const toast = useToast()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(manifest)
      toast("good", "Adressen er kopieret.")
    } catch {
      toast("bad", "Browseren tillod ikke kopiering. Markér adressen og kopiér den selv.")
    }
  }
  return (
    <Card>
      <CardHeader title={title} description={description} />
      <div className="space-y-3 px-5 pb-5">
        <label className="block text-sm font-medium" htmlFor={`${title}-url`}>Adresse til at installere tilføjelsen</label>
        <input id={`${title}-url`} readOnly value={manifest} onFocus={(event) => event.currentTarget.select()} className="w-full rounded-lg border border-line bg-surface-2 px-3 py-2 font-mono text-xs" />
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" onClick={() => void copy()}>Kopiér adressen</Button>
          <a href={stremioAppLink(manifest)} className="inline-flex items-center rounded-lg border border-line px-3 py-2 text-sm font-medium hover:bg-surface-2">Åbn i Stremio</a>
          {configure ? <a href={configure} target="_blank" rel="noreferrer noopener" className="inline-flex items-center rounded-lg border border-line px-3 py-2 text-sm font-medium hover:bg-surface-2">Flere links (samlinger)</a> : null}
        </div>
        <p className="text-sm text-text-2">I Nuvio: Indstillinger → Tilføjelser → indsæt adressen. I Stremio: indsæt den i søgefeltet under Tilføjelser, eller tryk Åbn i Stremio. Adressen virker som en adgangskode: del den kun med dem, der må se med.</p>
      </div>
    </Card>
  )
}

export function StremioAddonSection() {
  const query = useQuery({ queryKey: ["stremio-addon"], queryFn: ({ signal }) => loadStremioAddon(signal) })
  if (query.error) return <ErrorBox error={query.error} retry={() => query.refetch()} />
  if (query.isPending) return <Card><ListSkeleton rows={3} /></Card>
  const addon = query.data
  if (addon.error) {
    return (
      <div role="alert" className="rounded-xl border border-bad/30 bg-bad-soft p-4 text-sm text-bad">
        Tilføjelsen til Stremio og Nuvio kunne ikke starte: {addon.error}
      </div>
    )
  }
  if (!addon.enabled || !addon.manifest_url) {
    return (
      <Card>
        <Empty title="Tilføjelsen til Stremio og Nuvio er slået fra">
          Med den kan du se dit bibliotek og afspille film og serier fra Usenet direkte i Stremio og Nuvio. Installeret fra Cosmos-markedet: installér Media Manager igen med <b>Stremio and Nuvio addon</b> slået til (dine data bliver). Ellers: sæt <code>STREMIO_ENABLED=true</code> og <code>STREMIO_PUBLIC_BASE_URL</code> og giv tilføjelsen en adresse uden login (port 7000). Se vejledningen deploy/stremio/README.md.
        </Empty>
      </Card>
    )
  }
  return (
    <div className="space-y-6">
      <AddonLinks title="Stremio og Nuvio" description={`Dit bibliotek, kataloger og udgivelser fra Usenet afspillet gennem AltMount. Version ${addon.version ?? ""}.`} manifest={addon.manifest_url} configure={addon.configure_url} />
      {addon.kids_manifest_url ? <AddonLinks title="Børneprofil" description="Kun titler fra børnekataloget; installér den på børnenes profil." manifest={addon.kids_manifest_url} configure={addon.kids_configure_url} /> : null}
    </div>
  )
}
