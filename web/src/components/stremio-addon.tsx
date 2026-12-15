import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Check, ChevronDown, Copy, ExternalLink, Eye, EyeOff, Pencil, RefreshCw, Share2, Trash2 } from "lucide-react"
import { useEffect, useRef, useState, type FormEvent } from "react"

import { createStremioViewer, deleteStremioViewer, loadPlayback, loadStremioAddon, rotateStremioViewer, loadStremioViewers, renameStremioViewer, setStremioPlayback, type StreamDevice, updateStremioSettings, type APIStremioViewer } from "@/api/client"
import { chipColor, initials } from "@/components/icon-chip"
import { fieldClass } from "@/components/setup-forms"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader, Dialog, Empty, ErrorBox, ListSkeleton } from "@/components/ui"
import { StreamingSettingsCard } from "@/components/streaming-settings"
import { errorMessage, streamDevices } from "@/i18n"
import { networksPerViewer, sharedAddressNetworks } from "@/lib/playback"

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
      <div className="space-y-3 px-5 pb-5 pt-4">
        <label className="block text-sm font-medium" htmlFor={`${title}-url`}>Adresse til at installere tilføjelsen</label>
        <input id={`${title}-url`} readOnly value={manifest} onFocus={(event) => event.currentTarget.select()} className="w-full rounded-lg border border-line bg-surface-2 px-3 py-2 font-mono text-xs" />
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" onClick={() => void copy()}>Kopiér adressen</Button>
          <a href={stremioAppLink(manifest)} className="inline-flex min-h-10 items-center rounded-lg border border-line px-3 py-2 text-sm font-medium hover:bg-surface-2">Åbn i Stremio</a>
          {configure ? <a href={configure} target="_blank" rel="noreferrer noopener" className="inline-flex min-h-10 items-center rounded-lg border border-line px-3 py-2 text-sm font-medium hover:bg-surface-2">Flere links (samlinger)</a> : null}
        </div>
        <p className="text-sm text-text-2">I Nuvio: Indstillinger → Tilføjelser → indsæt adressen. I Stremio: indsæt den i søgefeltet under Tilføjelser, eller tryk Åbn i Stremio. Adressen virker som en adgangskode: del den kun med dem, der må se med.</p>
      </div>
    </Card>
  )
}

export function StremioAddonSection() {
  const toast = useToast()
  const queryClient = useQueryClient()
  const query = useQuery({ queryKey: ["stremio-addon"], queryFn: ({ signal }) => loadStremioAddon(signal) })
  const toggleShared = useMutation({
    mutationFn: (enabled: boolean) => updateStremioSettings(enabled),
    onSuccess: (updated) => {
      queryClient.setQueryData(["stremio-addon"], updated)
      toast("good", updated.shared_links_enabled ? "De fælles adresser er slået til igen." : "De fælles adresser er slået fra. Kun personlige adresser virker nu.")
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })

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
          Med den kan du se dit bibliotek og afspille film og serier fra Usenet direkte i Stremio og Nuvio. Installeret fra Cosmos-markedet: installér Media Manager igen med <b>Stremio- og Nuvio-tilføjelsen</b> slået til (dine data bliver). Ellers: sæt <code>STREMIO_ENABLED=true</code> og <code>STREMIO_PUBLIC_BASE_URL</code> og giv tilføjelsen en adresse uden login (port 7000). Se vejledningen deploy/stremio/README.md.
        </Empty>
      </Card>
    )
  }

  const sharedEnabled = addon.shared_links_enabled !== false

  return (
    <div className="space-y-6">
      <ViewersCard kids={Boolean(addon.kids_manifest_url)} />
      <StreamingSettingsCard />
      <Card>
        <CardHeader
          title={(
            <span className="inline-flex items-center gap-2">
              Fælles adresser
              <Badge tone={sharedEnabled ? "good" : "neutral"}>{sharedEnabled ? "Slået til" : "Slået fra"}</Badge>
            </span>
          )}
          description="Når alle har fået deres egen personlige adresse ovenfor, kan du slå de fælles adresser fra her — så kan kun personlige links bruges, og Afspilning viser altid præcis hvem der ser hvad."
          action={(
            <Button
              variant={sharedEnabled ? "secondary" : "primary"}
              busy={toggleShared.isPending}
              onClick={() => toggleShared.mutate(!sharedEnabled)}
            >
              {sharedEnabled ? "Slå fælles adresser fra" : "Slå fælles adresser til"}
            </Button>
          )}
        />
        {!sharedEnabled ? (
          <div className="px-5 py-4 text-sm text-text-2">
            De fælles adresser til voksen- og børneprofilen er slået fra. Alle personlige adresser i listen ovenfor virker som normalt.
          </div>
        ) : null}
      </Card>
      {sharedEnabled ? (
        <>
          <AddonLinks title="Stremio og Nuvio (fælles voksen-adresse)" description={`Dit bibliotek, kataloger og udgivelser fra Usenet afspillet gennem AltMount. Version ${addon.version ?? ""}.`} manifest={addon.manifest_url} configure={addon.configure_url} />
          {addon.kids_manifest_url ? <AddonLinks title="Børneprofil (fælles børne-adresse)" description="Kun titler fra børnekataloget; installér den på børnenes profil." manifest={addon.kids_manifest_url} configure={addon.kids_configure_url} /> : null}
        </>
      ) : null}
    </div>
  )
}

/** People with their own address, so Afspilning can say who watches what. */
// Unge (teen) and Børn (kids) both use the kids addon; Børn never shows the
// teen section, whichever address is installed.
const viewerProfiles: Record<string, string> = {
  main: "Voksenprofil",
  teen: "Ungeprofil",
  kids: "Børneprofil (uden Unge)",
}

// Guest passes: a personal address that stops working by itself.
const guestPassChoices = [
  { hours: 0, label: "Altid" },
  { hours: 48, label: "48 timer" },
  { hours: 24 * 7, label: "7 dage" },
  { hours: 24 * 30, label: "30 dage" },
]

const guestPassEnded = (at: string) => new Date(at).getTime() <= Date.now()

const guestPassEnd = (at?: string) =>
  at ? new Date(at).toLocaleString("da-DK", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }) : ""

function ViewersCard({ kids }: { kids: boolean }) {
  const toast = useToast()
  const client = useQueryClient()
  const viewers = useQuery({ queryKey: ["stremio-viewers"], queryFn: ({ signal }) => loadStremioViewers(signal) })
  const [name, setName] = useState("")
  const [profile, setProfile] = useState("main")
  const [access, setAccess] = useState(0)
  const add = useMutation({
    mutationFn: () => createStremioViewer(name.trim(), profile, access),
    onSuccess: (viewer) => {
      setName("")
      setAccess(0)
      void client.invalidateQueries({ queryKey: ["stremio-viewers"] })
      toast("good", `${viewer.name} har fået sin egen adresse.`)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const [renaming, setRenaming] = useState<APIStremioViewer | null>(null)
  const [renameText, setRenameText] = useState("")
  const [rotating, setRotating] = useState<APIStremioViewer | null>(null)
  const recent = useQuery({ queryKey: ["playback", 7], queryFn: ({ signal }) => loadPlayback(7, signal), staleTime: 60_000 })
  const networks = networksPerViewer(recent.data?.history ?? [])
  const rotate = useMutation({
    mutationFn: (viewer: APIStremioViewer) => rotateStremioViewer(viewer.name),
    onSuccess: (viewer) => {
      setRotating(null)
      client.setQueryData<APIStremioViewer[]>(["stremio-viewers"], (list) => list?.map((item) => (item.name === viewer.name ? viewer : item)))
      toast("good", `${viewer.name} har fået en ny adresse. Den gamle virker ikke længere – installér den nye på personens enheder.`)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const [removing, setRemoving] = useState<APIStremioViewer | null>(null)
  const remove = useMutation({
    mutationFn: (viewer: APIStremioViewer) => deleteStremioViewer(viewer.name),
    onSuccess: (_, viewer) => {
      setRemoving(null)
      toast("good", `${viewer.name}s adresse er slettet og virker ikke længere.`)
      void client.invalidateQueries({ queryKey: ["stremio-viewers"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const rename = useMutation({
    mutationFn: ({ viewer, newName }: { viewer: APIStremioViewer; newName: string }) => renameStremioViewer(viewer.name, newName),
    onSuccess: () => {
      setRenaming(null)
      void client.invalidateQueries({ queryKey: ["stremio-viewers"] })
      void client.invalidateQueries({ queryKey: ["playback"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const playback = useMutation({
    mutationFn: ({ viewer, setting }: { viewer: APIStremioViewer; setting: Parameters<typeof setStremioPlayback>[1] }) => setStremioPlayback(viewer.name, setting),
    onSuccess: (viewer, { setting }) => {
      client.setQueryData<APIStremioViewer[]>(["stremio-viewers"], (list) => list?.map((item) => (item.name === viewer.name ? viewer : item)))
      if ("max_concurrent_streams" in setting) {
        toast("good", setting.max_concurrent_streams ? `Grænsen for ${viewer.name} er nu ${setting.max_concurrent_streams}.` : `${viewer.name} har nu ubegrænset antal streams.`)
        return
      }
      if ("expires_in_hours" in setting) {
        toast("good", setting.expires_in_hours ? `${viewer.name}s adgang gælder nu til ${guestPassEnd(viewer.expires_at)}.` : `${viewer.name}s adresse virker nu, til du sletter den.`)
        return
      }
      if ("profile" in setting) {
        toast("good", setting.profile === "kids" ? `${viewer.name} ser nu børneprofilen uden Unge.` : `${viewer.name} ser nu ungeprofilen.`)
        return
      }
      toast("good", "device" in setting ? `${viewer.name} bruger nu indstillingen ${streamDevices[viewer.device ?? ""]}.` : `${viewer.name}: ${dolbyVisionText(viewer.dolby_vision ?? "")}`)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const [copiedName, setCopiedName] = useState<string | null>(null)
  const [revealedName, setRevealedName] = useState<string | null>(null)
  const [openName, setOpenName] = useState<string | null>(null)
  const copyTimer = useRef<number | undefined>(undefined)
  useEffect(() => () => { if (copyTimer.current) window.clearTimeout(copyTimer.current) }, [])
  const canShare = typeof navigator !== "undefined" && typeof navigator.share === "function"
  const copy = async (viewer: APIStremioViewer) => {
    try {
      await navigator.clipboard.writeText(viewer.manifest_url)
      setCopiedName(viewer.name)
      if (copyTimer.current) window.clearTimeout(copyTimer.current)
      copyTimer.current = window.setTimeout(() => setCopiedName(null), 2000)
      toast("good", `${viewer.name}s adresse er kopieret.`)
    } catch {
      toast("bad", "Browseren tillod ikke kopiering.")
    }
  }
  const copyMinSide = async (viewer: APIStremioViewer) => {
    if (!viewer.portal_url) return
    try {
      await navigator.clipboard.writeText(viewer.portal_url)
      toast("good", `${viewer.name}s Min side-link er kopieret.`)
    } catch {
      toast("bad", "Browseren tillod ikke kopiering.")
    }
  }
  const share = async (viewer: APIStremioViewer) => {
    try {
      await navigator.share({ title: `Media Manager · ${viewer.name}`, url: viewer.manifest_url })
    } catch {
      // Cancelled by the user.
    }
  }
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (name.trim()) add.mutate()
  }
  const submitRename = (event: FormEvent) => {
    event.preventDefault()
    const trimmed = renameText.trim()
    if (renaming && trimmed && trimmed !== renaming.name) rename.mutate({ viewer: renaming, newName: trimmed })
  }
  return (
    <Card>
      <CardHeader title="Personer" description="Giv hver person sin egen adresse, så Afspilning viser præcis hvem der ser hvad. Installér adressen i personens Nuvio-profil i stedet for den fælles adresse." />
      {viewers.error ? <div className="px-5 pb-3 pt-3"><ErrorBox error={viewers.error} retry={() => viewers.refetch()} /></div> : null}
      {(viewers.data ?? []).length > 0 ? (
        <p className="border-b border-line bg-surface-2/50 px-5 py-2.5 text-xs text-text-2">
          <strong className="font-medium text-text">Enhed</strong> ændrer rækkefølgen for alle, der bruger adressen. Automatisk følger profilens normale rækkefølge. 4K-tv foretrækker høj opløsning, HD-tv foretrækker 1080p og Mobil mindre HD-filer. Børneprofiler prioriterer stadig dansk tale.
          <br />Vælg <em>Nej</em> under Dolby Vision, hvis dit tv viser forkerte farver. Så skjules filer, som kræver Dolby Vision, når der er andre valg.
        </p>
      ) : null}
      <ul className="divide-y divide-line">
        {(viewers.data ?? []).map((viewer) => {
          const isCopied = copiedName === viewer.name
          const isRevealed = revealedName === viewer.name
          const isOpen = openName === viewer.name
          const iconButton = "inline-flex size-10 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text"
          return (
            <li key={viewer.name} className="px-5 py-3">
              <div className="flex flex-col gap-3 xl:flex-row xl:items-center">
                <div className="flex min-w-0 flex-1 items-center gap-3">
                  <span aria-hidden className="flex size-8 shrink-0 items-center justify-center rounded-full text-xs font-bold text-white" style={{ background: chipColor(viewer.name) }}>{initials(viewer.name)}</span>
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium">{viewer.name}</div>
                    <div className="text-xs text-text-3">
                      {viewerProfiles[viewer.profile] ?? "Voksenprofil"}
                      {viewer.expires_at ? (
                        guestPassEnded(viewer.expires_at)
                          ? <span className="ml-1 font-medium text-bad">· Gæstepas udløbet</span>
                          : <span className="ml-1">· Gæstepas til {guestPassEnd(viewer.expires_at)}</span>
                      ) : null}
                      {(networks.get(viewer.name) ?? 0) >= sharedAddressNetworks ? (
                        <span className="ml-1 font-medium text-warn">· Brugt fra {networks.get(viewer.name)} steder de sidste 7 dage – er adressen delt?</span>
                      ) : null}
                    </div>
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-2 xl:justify-end">
                  <Button className="h-8 text-xs" onClick={() => void copy(viewer)}>
                    {isCopied ? <Check aria-hidden className="size-3.5 text-good" /> : <Copy aria-hidden className="size-3.5" />}
                    {isCopied ? "Kopieret" : "Kopiér adresse"}
                  </Button>
                  <a
                    href={stremioAppLink(viewer.manifest_url)}
                    aria-label={`Åbn ${viewer.name}s adresse i Stremio`}
                    title="Åbn i Stremio"
                    className="inline-flex min-h-10 min-w-10 items-center justify-center gap-1 rounded-lg border border-line bg-surface px-2.5 text-xs font-medium text-text hover:bg-surface-2"
                  >
                    <ExternalLink aria-hidden className="size-3.5" />
                    <span className="hidden xl:inline">Stremio</span>
                  </a>
                  {viewer.portal_url ? (
                    <a
                      href={viewer.portal_url}
                      target="_blank"
                      rel="noreferrer"
                      aria-label={`Min side for ${viewer.name}`}
                      title="Personens egen side: hjælp til at installere, tv-valg og hvad de har set. Send linket til personen."
                      className="inline-flex min-h-10 items-center gap-1 rounded-lg border border-line bg-surface px-2.5 text-xs font-medium text-text hover:bg-surface-2"
                    >
                      <ExternalLink aria-hidden className="size-3.5" />
                      Min side
                    </a>
                  ) : null}
                  <button
                    type="button"
                    aria-label={`Indstillinger for ${viewer.name}`}
                    aria-expanded={isOpen}
                    onClick={() => setOpenName(isOpen ? null : viewer.name)}
                    className="inline-flex min-h-10 items-center gap-1 rounded-lg border border-line bg-surface px-2.5 text-xs font-medium text-text hover:bg-surface-2"
                  >
                    Indstillinger
                    <ChevronDown aria-hidden className={`size-3.5 transition-transform ${isOpen ? "rotate-180" : ""}`} />
                  </button>
                </div>
              </div>
              {isOpen ? (
                <div className="mt-3 rounded-xl border border-line bg-surface-2/50 p-3">
                  <div className="flex flex-wrap items-end gap-x-4 gap-y-3">
                    {viewer.profile !== "main" ? (
                      <label className="text-xs text-text-3">
                        Profil
                        <select
                          aria-label={`Profil for ${viewer.name}`}
                          value={viewer.profile}
                          disabled={playback.isPending}
                          onChange={(event) => playback.mutate({ viewer, setting: { profile: event.target.value as "teen" | "kids" } })}
                          className="ml-2 h-10 rounded-lg border border-line bg-surface px-2 text-sm text-text"
                        >
                          <option value="teen">Unge</option>
                          <option value="kids">Børn</option>
                        </select>
                      </label>
                    ) : null}
                    {viewer.expires_at ? (
                      <label className="text-xs text-text-3">
                        Forlæng
                        <select
                          aria-label={`Forlæng ${viewer.name}s adgang`}
                          value=""
                          disabled={playback.isPending}
                          onChange={(event) => { if (event.target.value !== "") playback.mutate({ viewer, setting: { expires_in_hours: Number(event.target.value) } }) }}
                          className="ml-2 h-10 rounded-lg border border-line bg-surface px-2 text-sm text-text"
                        >
                          <option value="">Vælg</option>
                          {guestPassChoices.filter((choice) => choice.hours).map((choice) => <option key={choice.hours} value={choice.hours}>{choice.label} fra nu</option>)}
                          <option value="0">Altid</option>
                        </select>
                      </label>
                    ) : null}
                    <label className="text-xs text-text-3">
                      Samtidige streams
                      <select
                        aria-label={`Samtidige streams for ${viewer.name}`}
                        value={viewer.max_concurrent_streams ?? 0}
                        disabled={playback.isPending}
                        onChange={(event) => playback.mutate({ viewer, setting: { max_concurrent_streams: Number(event.target.value) } })}
                        className="ml-2 h-10 rounded-lg border border-line bg-surface px-2 text-sm text-text"
                      >
                        <option value="0">Ubegrænset</option>
                        {Array.from({ length: 5 }, (_, i) => <option key={i} value={i + 1}>{i + 1}</option>)}
                      </select>
                    </label>
                    <label className="text-xs text-text-3">
                      Enhed
                      <select
                        aria-label={`Enhed for ${viewer.name}`}
                        value={viewer.device ?? ""}
                        disabled={playback.isPending}
                        onChange={(event) => playback.mutate({ viewer, setting: { device: event.target.value as StreamDevice } })}
                        className="ml-2 h-10 rounded-lg border border-line bg-surface px-2 text-sm text-text"
                      >
                        {Object.entries(streamDevices).map(([code, label]) => <option key={code} value={code}>{label}</option>)}
                      </select>
                    </label>
                    <label className="text-xs text-text-3">
                      Dolby Vision-tv
                      <select
                        aria-label={`Kan ${viewer.name}s tv vise Dolby Vision?`}
                        value={viewer.dolby_vision ?? ""}
                        disabled={playback.isPending}
                        onChange={(event) => playback.mutate({ viewer, setting: { dolby_vision: event.target.value as "yes" | "no" | "" } })}
                        className="ml-2 h-10 rounded-lg border border-line bg-surface px-2 text-sm text-text"
                      >
                        <option value="">Ved ikke</option>
                        <option value="yes">Ja</option>
                        <option value="no">Nej</option>
                      </select>
                    </label>
                  </div>
                  <div className="mt-3 flex flex-wrap items-center gap-1 border-t border-line pt-3">
                    {canShare ? (
                      <button type="button" aria-label={`Del ${viewer.name}s adresse`} title="Del adresse" onClick={() => void share(viewer)} className={iconButton}><Share2 className="size-4" /></button>
                    ) : null}
                    {viewer.portal_url ? (
                      <button
                        type="button"
                        aria-label={`Kopiér ${viewer.name}s Min side-link`}
                        title="Kopiér Min side-link"
                        onClick={() => void copyMinSide(viewer)}
                        className={iconButton}
                      >
                        <Copy aria-hidden className="size-4" />
                      </button>
                    ) : null}
                    <button type="button" aria-label={isRevealed ? `Skjul ${viewer.name}s adresse` : `Vis ${viewer.name}s adresse`} aria-expanded={isRevealed} title={isRevealed ? "Skjul adresse" : "Vis adresse"} onClick={() => setRevealedName(isRevealed ? null : viewer.name)} className={iconButton}>
                      {isRevealed ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
                    </button>
                    <button type="button" aria-label={`Omdøb ${viewer.name}`} title="Omdøb" onClick={() => { setRenaming(viewer); setRenameText(viewer.name) }} className={iconButton}><Pencil className="size-4" /></button>
                    <button type="button" aria-label={`Ny adresse til ${viewer.name}`} title="Ny adresse (den gamle holder op med at virke)" onClick={() => setRotating(viewer)} className={iconButton}><RefreshCw className="size-4" /></button>
                    <button type="button" aria-label={`Slet ${viewer.name}`} title="Slet" onClick={() => setRemoving(viewer)} className={`${iconButton} hover:text-bad`}><Trash2 className="size-4" /></button>
                  </div>
                </div>
              ) : null}
              {isRevealed ? (
                <input
                  readOnly
                  aria-label={`${viewer.name}s personlige adresse`}
                  value={viewer.manifest_url}
                  onFocus={(event) => event.currentTarget.select()}
                  className="mt-2.5 h-9 w-full rounded-lg border border-line bg-surface-2 px-3 font-mono text-xs text-text-2"
                />
              ) : null}
            </li>
          )
        })}
      </ul>
      <form onSubmit={submit} className="flex flex-wrap items-end gap-3 border-t border-line px-5 py-4">
        <label className="min-w-40 flex-1 text-sm font-medium">Navn<input value={name} onChange={(event) => setName(event.target.value)} maxLength={40} placeholder="Fx Mor eller Liv" className={fieldClass} /></label>
        {kids ? (
          <label className="text-sm font-medium">Profil<select value={profile} onChange={(event) => setProfile(event.target.value)} className={fieldClass}><option value="main">Voksen</option><option value="teen">Unge</option><option value="kids">Børn</option></select></label>
        ) : null}
        <label className="text-sm font-medium">Adgang<select value={access} onChange={(event) => setAccess(Number(event.target.value))} className={fieldClass}>{guestPassChoices.map((choice) => <option key={choice.hours} value={choice.hours}>{choice.hours ? `Gæstepas, ${choice.label}` : choice.label}</option>)}</select></label>
        <Button variant="primary" type="submit" busy={add.isPending} disabled={!name.trim()}>Tilføj person</Button>
      </form>
      <Dialog
        open={renaming !== null}
        onClose={() => { if (!rename.isPending) setRenaming(null) }}
        title={renaming ? `Omdøb ${renaming.name}` : "Omdøb"}
        footer={
          <>
            <Button variant="ghost" disabled={rename.isPending} onClick={() => setRenaming(null)}>Fortryd</Button>
            <Button variant="primary" busy={rename.isPending} disabled={!renameText.trim() || renameText.trim() === renaming?.name} onClick={() => { const trimmed = renameText.trim(); if (renaming && trimmed) rename.mutate({ viewer: renaming, newName: trimmed }) }}>Gem navn</Button>
          </>
        }
      >
        {renaming ? (
          <form onSubmit={submitRename}>
            <p className="mb-3">Adressen i Nuvio eller Stremio ændrer sig ikke; fremtidige afspilninger vises under det nye navn.</p>
            <label className="block text-sm font-medium text-text">Nyt navn<input autoFocus value={renameText} onChange={(event) => setRenameText(event.target.value)} maxLength={40} className={fieldClass} /></label>
          </form>
        ) : null}
      </Dialog>
      <Dialog
        open={removing !== null}
        onClose={() => { if (!remove.isPending) setRemoving(null) }}
        title={removing ? `Slet ${removing.name}?` : "Slet"}
        footer={
          <>
            <Button variant="ghost" disabled={remove.isPending} onClick={() => setRemoving(null)}>Fortryd</Button>
            <Button variant="danger" busy={remove.isPending} onClick={() => { if (removing) remove.mutate(removing) }}>Slet adresse</Button>
          </>
        }
      >
        {removing ? `${removing.name}s adresse holder op med at virke med det samme i Stremio og Nuvio.` : null}
      </Dialog>
      <Dialog
        open={rotating !== null}
        onClose={() => { if (!rotate.isPending) setRotating(null) }}
        title={rotating ? `Ny adresse til ${rotating.name}?` : "Ny adresse"}
        footer={
          <>
            <Button variant="ghost" disabled={rotate.isPending} onClick={() => setRotating(null)}>Fortryd</Button>
            <Button variant="primary" busy={rotate.isPending} onClick={() => { if (rotating) rotate.mutate(rotating) }}>Lav ny adresse</Button>
          </>
        }
      >
        {rotating ? `Den nuværende adresse holder op med at virke med det samme. ${rotating.name} beholder sine indstillinger, Min liste og historik, men den nye adresse skal installeres på personens enheder. Brug det, hvis adressen er blevet delt med nogen.` : null}
      </Dialog>
    </Card>
  )
}

// dolbyVisionText says what a person's Dolby Vision choice does to their lists.
function dolbyVisionText(choice: string): string {
  switch (choice) {
    case "yes":
      return "Dolby Vision-filer vises som alle andre."
    case "no":
      return "Filer, der kræver Dolby Vision, skjules, når der er andre valg."
    default:
      return "Filer, der kun virker på Dolby Vision-tv, får en advarsel."
  }
}
