import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useState } from "react"

import { loadStreamingSettings, saveStreamingSettings, type APIStreamingSettings } from "@/api/client"
import { SettingsCard, SwitchRow } from "@/components/settings-design"
import { useToast } from "@/components/toast"
import { Button, ErrorBox, ListSkeleton } from "@/components/ui"
import { errorMessage } from "@/i18n"

const profileNames: Record<string, string> = { main: "Voksen", kids: "Børn og Unge" }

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
    <div className="flex flex-col gap-4">
      <SwitchRow
        id="shield"
        title="Afspilningsskjold"
        help="Klargøring, målinger og katalogbygning i baggrunden holder pause, mens nogen ser noget, så afspilningen får forbindelsen og disken for sig selv."
        checked={draft.playback_shield}
        onChange={(value) => setDraft({ ...draft, playback_shield: value })}
      />
      <div className="border-t border-line pt-4">
        <h3 className="text-sm font-semibold">Måling og klargøring</h3>
        <p className="mt-1 max-w-2xl text-sm leading-relaxed text-text-2">Indstillinger, der før krævede ændringer på serveren. De gælder med det samme og huskes ved genstart.</p>
      </div>
      <div className="divide-y divide-line">
        {Object.entries(draft.profiles).map(([id, profile]) => (
          <div key={id} className="py-2">
            <h4 className="pt-2 text-sm font-semibold">{profileNames[id] ?? id}</h4>
            <SwitchRow
              id={`measure-${id}`}
              title="Mål valgene, når en liste åbnes"
              help={id === "kids" ? "Måler højst én udgave, når der mangler en klar udgave med bekræftet dansk tale. Det kan koste ét grab." : "Måler højst én udgave, når der mangler en klar udgave. Det kan koste ét grab."}
              checked={profile.measure_on_open}
              onChange={(value) => setProfile(id, { measure_on_open: value })}
            />
            <div className="flex flex-wrap items-start justify-between gap-3 py-3">
              <div className="min-w-0">
                <label htmlFor={`night-${id}`} className="text-sm font-semibold">Gør klar om natten</label>
                <p className="mt-0.5 max-w-[66ch] text-xs leading-relaxed text-text-2">Måler og gør film klar, så de starter med det samme. Tom = slået fra. Ændringen flytter kun næste kørsel.</p>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <input id={`night-${id}`} type="time" value={profile.premeasure_at} onChange={(event) => setProfile(id, { premeasure_at: event.target.value })} className="w-auto rounded-lg border border-line bg-surface px-2 text-sm" />
                {profile.premeasure_at ? <Button variant="ghost" className="h-9 text-xs" onClick={() => setProfile(id, { premeasure_at: "" })}>Slå fra</Button> : null}
              </div>
            </div>
          </div>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-3 border-t border-line pt-3">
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
    <SettingsCard
      title="Afspilningsskjold"
      description="Indstillinger, der før krævede ændringer på serveren. De gælder med det samme og huskes ved genstart."
    >
      {settings.error ? <ErrorBox error={settings.error} retry={() => settings.refetch()} /> : null}
      {!settings.data && !settings.error ? <ListSkeleton rows={3} /> : null}
      {settings.data ? <Editor key={JSON.stringify(settings.data)} initial={settings.data} /> : null}
    </SettingsCard>
  )
}
