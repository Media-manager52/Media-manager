import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useState } from "react"

import { loadStreamingSettings, saveStreamingSettings, type APIStreamingSettings } from "@/api/client"
import { useToast } from "@/components/toast"
import { Button, Card, CardHeader, ErrorBox, ListSkeleton } from "@/components/ui"
import { errorMessage } from "@/i18n"

const profileNames: Record<string, string> = { main: "Voksen", kids: "Børn og Unge" }

function Switch({ id, label, help, checked, onChange }: { id: string; label: string; help: string; checked: boolean; onChange: (value: boolean) => void }) {
  return (
    <div className="flex items-start justify-between gap-4 py-3">
      <div>
        <div id={id} className="text-sm font-medium">{label}</div>
        <p id={`${id}-help`} className="text-xs text-text-2">{help}</p>
      </div>
      <button type="button" role="switch" aria-checked={checked} aria-labelledby={id} aria-describedby={`${id}-help`} onClick={() => onChange(!checked)}
        className={`relative h-7 w-12 shrink-0 rounded-full border border-line transition-colors ${checked ? "bg-accent" : "bg-surface-2"}`}>
        <span aria-hidden className={`absolute top-0.5 size-5.5 rounded-full bg-white shadow transition-all ${checked ? "left-[1.4rem]" : "left-0.5"}`} />
      </button>
    </div>
  )
}

function Editor({ initial }: { initial: APIStreamingSettings }) {
  const toast = useToast()
  const client = useQueryClient()
  const [draft, setDraft] = useState(initial)
  const save = useMutation({
    mutationFn: () => saveStreamingSettings({ playback_shield: draft.playback_shield, profiles: draft.profiles }),
    onSuccess: (saved) => {
      client.setQueryData(["streaming-settings"], saved)
      toast("good", "Gemt. Det gælder med det samme.")
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const setProfile = (id: string, change: Partial<APIStreamingSettings["profiles"][string]>) =>
    setDraft({ ...draft, profiles: { ...draft.profiles, [id]: { ...draft.profiles[id], ...change } } })
  const changed = JSON.stringify(draft) !== JSON.stringify(initial)
  return (
    <div className="px-5 pb-5">
      <div className="divide-y divide-line">
        <Switch id="shield" label="Afspilningsskjold" help="Klargøring, målinger og katalogbygning i baggrunden holder pause, mens nogen ser noget, så afspilningen får forbindelsen og disken for sig selv." checked={draft.playback_shield} onChange={(value) => setDraft({ ...draft, playback_shield: value })} />
        {Object.entries(draft.profiles).map(([id, profile]) => (
          <div key={id} className="py-2">
            <h3 className="pt-2 text-sm font-semibold">{profileNames[id] ?? id}</h3>
            <Switch id={`measure-${id}`} label="Mål valgene, når en liste åbnes" help="Tjekker sprog og undertekster på de øverste valg, så de bedste står først. Bruger lidt af indexernes kvote." checked={profile.measure_on_open} onChange={(value) => setProfile(id, { measure_on_open: value })} />
            <div className="flex flex-wrap items-center justify-between gap-3 py-3">
              <div>
                <label htmlFor={`night-${id}`} className="text-sm font-medium">Gør klar om natten</label>
                <p className="text-xs text-text-2">Måler og gør film klar, så de starter med det samme. Tom = slået fra. Ændringen flytter kun næste kørsel.</p>
              </div>
              <div className="flex items-center gap-2">
                <input id={`night-${id}`} type="time" value={profile.premeasure_at} onChange={(event) => setProfile(id, { premeasure_at: event.target.value })} className="h-9 rounded-lg border border-line bg-surface px-2 text-sm" />
                {profile.premeasure_at ? <Button variant="ghost" className="h-9 text-xs" onClick={() => setProfile(id, { premeasure_at: "" })}>Slå fra</Button> : null}
              </div>
            </div>
          </div>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-3 pt-2">
        <Button variant="primary" busy={save.isPending} disabled={!changed} onClick={() => save.mutate()}>Gem</Button>
        <span className="text-xs text-text-3">{initial.saved ? "Dine egne indstillinger bruges." : "Serverens standardindstillinger bruges, til du gemmer."}</span>
      </div>
    </div>
  )
}

/** Indstillinger → Stremio og Nuvio: the addon settings that used to need the server's .env files. */
export function StreamingSettingsCard() {
  const settings = useQuery({ queryKey: ["streaming-settings"], queryFn: ({ signal }) => loadStreamingSettings(signal) })
  return (
    <Card>
      <CardHeader title="Måling og klargøring" description="Indstillinger, der før krævede ændringer på serveren. De gælder med det samme og huskes ved genstart." />
      {settings.error ? <div className="px-5 pb-5"><ErrorBox error={settings.error} retry={() => settings.refetch()} /></div> : null}
      {!settings.data && !settings.error ? <ListSkeleton rows={3} /> : null}
      {settings.data ? <Editor key={JSON.stringify(settings.data)} initial={settings.data} /> : null}
    </Card>
  )
}
