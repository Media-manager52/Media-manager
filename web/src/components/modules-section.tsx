import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { loadModules, saveModules } from "@/api/client"
import { useToast } from "@/components/toast"
import { Card, CardHeader, ErrorBox, ListSkeleton } from "@/components/ui"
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
        <button
          type="button"
          role="switch"
          aria-checked={on}
          aria-labelledby="module-plex"
          aria-describedby="module-plex-help"
          disabled={save.isPending}
          onClick={() => save.mutate({ plex_library: !on })}
          className={`relative h-7 w-12 shrink-0 rounded-full border border-line transition-colors ${on ? "bg-accent" : "bg-surface-2"}`}
        >
          <span aria-hidden className={`absolute top-0.5 size-5.5 rounded-full bg-white shadow transition-all ${on ? "left-[1.4rem]" : "left-0.5"}`} />
        </button>
      </div>
    </Card>
  )
}
