import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { RefreshCw } from "lucide-react"
import { useState } from "react"

import { loadNuvioSync, requestNuvioSync } from "@/api/client"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, CardHeader, Dialog } from "@/components/ui"
import { formatDateTime, formatRelative } from "@/format"
import { errorMessage } from "@/i18n"

/** Check or update every Nuvio profile through the host's profile helper. */
export function NuvioProfilesCard() {
  const toast = useToast()
  const client = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const status = useQuery({
    queryKey: ["nuvio-profiles"],
    queryFn: ({ signal }) => loadNuvioSync(signal),
    refetchInterval: (query) => (query.state.data?.pending ? 3000 : false),
  })
  const run = useMutation({
    mutationFn: requestNuvioSync,
    onSuccess: (_, mode) => {
      setConfirming(false)
      toast("good", mode === "apply" ? "Profilerne opdateres nu. Det tager et minut." : "Profilerne tjekkes nu.")
      void client.invalidateQueries({ queryKey: ["nuvio-profiles"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const data = status.data
  if (!data?.available) return null
  const pending = data.pending
  const last = data.last
  return (
    <Card>
      <CardHeader
        title="Nuvio-profiler"
        description="Send rækker, samlinger, udseende og forside ud til alle Nuvio-profiler. Tjek viser først, hvad der vil ændre sig; ingen andre samlinger røres, og der tages backup."
        action={pending ? <Badge tone="info"><RefreshCw aria-hidden className="size-3 animate-spin" />{pending.mode === "apply" ? "Opdaterer" : "Tjekker"}</Badge> : null}
      />
      <div className="space-y-3 px-5 pb-5">
        <div className="flex flex-wrap gap-2">
          <Button busy={run.isPending && run.variables === "check"} disabled={!!pending} onClick={() => run.mutate("check")}>Tjek profilerne</Button>
          <Button variant="primary" disabled={!!pending} onClick={() => setConfirming(true)}>Opdater alle profiler</Button>
        </div>
        {last ? (
          <div className="text-sm">
            <p>
              <span className={last.ok ? "font-medium text-good" : "font-medium text-bad"}>{last.ok ? (last.mode === "apply" ? "Opdateret" : "Tjekket") : "Fejlede"}</span>{" "}
              <span className="text-text-2" title={formatDateTime(last.finished_at)}>{formatRelative(last.finished_at)} · {last.summary}</span>
            </p>
            <details className="mt-2">
              <summary className="min-h-10 cursor-pointer py-2.5 text-text-2 hover:text-text">Vis detaljer pr. profil</summary>
              <pre className="mt-2 max-h-80 overflow-auto rounded-lg bg-surface-2 p-3 text-xs">{last.output.join("\n")}</pre>
            </details>
          </div>
        ) : null}
      </div>
      <Dialog
        open={confirming}
        onClose={() => { if (!run.isPending) setConfirming(false) }}
        title="Opdater alle Nuvio-profiler?"
        footer={<>
          <Button variant="ghost" disabled={run.isPending} onClick={() => setConfirming(false)}>Fortryd</Button>
          <Button variant="primary" busy={run.isPending} onClick={() => run.mutate("apply")}>Opdater</Button>
        </>}
      >
        <p className="text-sm text-text-2">Alle profiler i listen får de nyeste rækker, samlinger, udseende og forside. Der tages backup af hver profil først. Det kan tage et minut, og tv'erne viser ændringen næste gang Nuvio åbnes.</p>
      </Dialog>
    </Card>
  )
}
