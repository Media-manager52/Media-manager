import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Upload } from "lucide-react"
import { useState } from "react"

import { approveProwlarrImport, uploadProwlarrBackup, type APIProwlarrImport } from "@/api/client"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader } from "@/components/ui"
import { pluralize } from "@/format"
import { errorMessage, translateDetail } from "@/i18n"

/** Kilder → Hent fra Prowlarr: read a Prowlarr backup and add its indexers (turned off). */
export function ProwlarrImportCard() {
  const toast = useToast()
  const client = useQueryClient()
  const [review, setReview] = useState<APIProwlarrImport | null>(null)
  const [chosen, setChosen] = useState<Record<string, string>>({})
  const upload = useMutation({
    mutationFn: uploadProwlarrBackup,
    onSuccess: (result) => {
      setReview(result)
      setChosen({})
      toast("good", `${pluralize(result.candidates.length, "indexer", "indexere")} fundet i backuppen.`)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const approve = useMutation({
    mutationFn: () => approveProwlarrImport(review!.id, Object.entries(chosen).map(([id, secret_ref]) => ({ id, secret_ref: secret_ref.trim() }))),
    onSuccess: (result) => {
      setReview(result)
      setChosen({})
      toast("good", "Indexerne er tilføjet, men slået fra. Læg deres API-nøgler ind og slå dem til under Kilder.")
      for (const queryKey of [["indexers"], ["settings", "integrations"], ["setup"], ["health"]]) void client.invalidateQueries({ queryKey })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const ready = Object.keys(chosen).length > 0 && Object.values(chosen).every((ref) => ref.trim())
  return (
    <Card>
      <CardHeader title="Hent indexere fra Prowlarr" description="Upload en Prowlarr-backup (.zip fra Prowlarr → System → Backup). Indexerne vises først, og de du vælger, tilføjes slået fra. API-nøglerne forlader aldrig serveren." />
      <div className="space-y-3 p-5">
        <label className="inline-flex min-h-10 cursor-pointer items-center gap-2 rounded-lg border border-line bg-surface px-3 text-sm font-medium hover:bg-surface-2">
          <Upload aria-hidden className="size-4" />
          {upload.isPending ? "Læser backup…" : "Vælg Prowlarr-backup"}
          <input type="file" accept=".zip,application/zip" className="sr-only" aria-label="Prowlarr-backup" onChange={(event) => { const file = event.target.files?.[0]; if (file) upload.mutate(file); event.target.value = "" }} />
        </label>
        {review ? (
          <>
            <ul className="divide-y divide-line rounded-lg border border-line" aria-label="Indexere i backuppen">
              {review.candidates.map((candidate) => {
                const done = Boolean(candidate.created_instance_id)
                const selected = candidate.id in chosen
                return (
                  <li key={candidate.id} className="space-y-1.5 px-3 py-2 text-sm">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <label className="flex items-center gap-2 font-medium">
                        <input type="checkbox" disabled={done} checked={selected} onChange={(event) => {
                          const next = { ...chosen }
                          if (event.target.checked) next[candidate.id] = candidate.secret_ref ?? ""
                          else delete next[candidate.id]
                          setChosen(next)
                        }} />
                        {candidate.name}
                      </label>
                      <span className="flex gap-1.5">
                        <Badge>{candidate.implementation}</Badge>
                        {done ? <Badge tone="good">Tilføjet</Badge> : null}
                        {candidate.attention_detail ? <Badge tone="warn">Se detaljer</Badge> : null}
                      </span>
                    </div>
                    <p className="break-all text-xs text-text-3">{candidate.base_url}{candidate.attention_detail ? ` · ${translateDetail(candidate.attention_detail)}` : ""}</p>
                    {selected ? (
                      <label className="block text-xs font-medium">
                        Navnet på API-nøglen (i serverens .env.integrations)
                        <input value={chosen[candidate.id]} onChange={(event) => setChosen({ ...chosen, [candidate.id]: event.target.value })} className="mt-1 h-8 w-full rounded-lg border border-line bg-surface px-2 font-mono text-xs" />
                      </label>
                    ) : null}
                  </li>
                )
              })}
            </ul>
            <Button variant="primary" busy={approve.isPending} disabled={!ready} onClick={() => approve.mutate()}>Tilføj valgte (slået fra)</Button>
          </>
        ) : null}
      </div>
    </Card>
  )
}
