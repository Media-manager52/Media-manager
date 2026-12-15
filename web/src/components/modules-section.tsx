import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { loadModules, saveModules } from "@/api/client"
import { useToast } from "@/components/toast"
import { Card, CardHeader, ErrorBox, ListSkeleton, Switch } from "@/components/ui"
import { errorMessage } from "@/i18n"

/** Indstillinger → Moduler: show or hide optional parts of the website. */
export function ModulesSection() {
  const toast = useToast()
  const client = useQueryClient()
  const modules = useQuery({ queryKey: ["modules"], queryFn: ({ signal }) => loadModules(signal) })
  const save = useMutation({
    mutationFn: saveModules,
    onSuccess: (saved) => {
      client.setQueryData(["modules"], saved)
      toast("good", saved.plex_library ? "Plex og bibliotek vises igen i menuen." : "Plex og bibliotek er skjult fra menuen.")
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  if (modules.error) return <ErrorBox error={modules.error} retry={() => modules.refetch()} />
  if (!modules.data) return <Card><ListSkeleton rows={2} /></Card>
  const on = modules.data.plex_library
  return (
    <Card>
      <CardHeader title="Moduler" description="Vælg hvilke dele af Media Manager, menuen viser. Intet slettes, og en skjult side kan stadig åbnes med et direkte link." />
      <div className="flex items-start justify-between gap-4 px-5 pb-5">
        <div>
          <div id="module-plex" className="font-medium">Plex og bibliotek</div>
          <p id="module-plex-help" className="mt-0.5 text-sm text-text-2">
            Bibliotek, Film, Serier, Find manglende, Tilføj, Kalender, Kræver handling, Anmodninger, Arbejde og Lister. Slå fra, hvis du kun bruger Nuvio og Stremio.
          </p>
        </div>
        <Switch checked={on} onChange={(next) => save.mutate({ plex_library: next })} disabled={save.isPending} labelledBy="module-plex" describedBy="module-plex-help" />
      </div>
    </Card>
  )
}
