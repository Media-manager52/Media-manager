import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useState } from "react"

import { createReleaseBlock, loadReleaseCandidates } from "@/api/client"
import { useToast } from "@/components/toast"
import { Button, Dialog, Empty, ErrorBox, ListSkeleton } from "@/components/ui"
import { formatBytes, formatRelative } from "@/format"
import { errorMessage } from "@/i18n"
import { scopeLabel } from "@/lib/links"

/** One release the owner can block, from a workflow or the recent-release list. */
export type BlockableRelease = {
  id: string
  title: string
  indexerName: string
  mediaTitle?: string
  mediaYear?: number
  variant?: string
}

type BlockReleaseDialogProps = {
  /** A candidate already chosen on a workflow page; otherwise the dialog lists recent releases. */
  candidate?: BlockableRelease
  /** The workflow's variant; decides whether a season-pack block is offered. */
  variant?: string
  /** When set, the workflow page refreshes after a block is created. */
  workflowID?: string
  onClose: () => void
}

const field = "mt-1 h-9 w-full rounded-lg border border-line bg-surface px-3 text-sm text-text"

function candidateMeta(item: BlockableRelease & { sizeBytes?: number; lastObservedAt?: string }): string {
  const title = [item.mediaTitle, item.mediaYear].filter(Boolean).join(" ")
  return [
    title,
    scopeLabel(item.variant),
    item.indexerName.replace(/\s*\{DK\}\s*/i, ""),
    item.sizeBytes ? formatBytes(item.sizeBytes) : "",
    item.lastObservedAt ? `set ${formatRelative(item.lastObservedAt)}` : "",
  ].filter(Boolean).join(" · ")
}

/** Blocks a stored release candidate, chosen on a workflow or from recently observed releases. */
export function BlockReleaseDialog({ candidate, variant, workflowID, onClose }: BlockReleaseDialogProps) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const [selected, setSelected] = useState<BlockableRelease | null>(candidate ?? null)
  const [filter, setFilter] = useState("")
  const [scope, setScope] = useState<"native_release" | "pack_release">("native_release")
  const [retention, setRetention] = useState<"30" | "90" | "">("90")
  const [reason, setReason] = useState("")
  const recent = useQuery({
    queryKey: ["release-candidates"],
    queryFn: ({ signal }) => loadReleaseCandidates(signal),
    enabled: !candidate,
    refetchInterval: candidate ? false : 60_000,
  })
  const mutation = useMutation({
    mutationFn: () => createReleaseBlock({
      candidate_id: selected!.id,
      scope,
      reason: reason.trim(),
      ...(retention ? { retention_days: Number(retention) as 30 | 90 } : {}),
    }),
    onSuccess: async () => {
      toast("good", "Udgivelsen er blokeret. Du kan altid fjerne blokeringen under Kilder.")
      onClose()
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["blocklist"] }),
        queryClient.invalidateQueries({ queryKey: ["release-candidates"] }),
        workflowID ? queryClient.invalidateQueries({ queryKey: ["workflow", workflowID] }) : Promise.resolve(),
        workflowID ? queryClient.invalidateQueries({ queryKey: ["workflow", workflowID, "candidates"] }) : Promise.resolve(),
      ])
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const selectedVariant = candidate ? variant : selected?.variant
  const isSeason = Boolean(selectedVariant?.startsWith("season:"))
  const trimmedReason = reason.trim()
  const valid = Boolean(selected) && trimmedReason.length >= 3 && trimmedReason.length <= 500
  const needle = filter.trim().toLowerCase()
  const candidates = (recent.data ?? []).filter((item) => !needle || [item.title, item.media_title, item.indexer_name].some((value) => value.toLowerCase().includes(needle)))

  const choose = (item: BlockableRelease) => {
    setSelected(item)
    setScope("native_release")
    setReason("")
  }

  return (
    <Dialog
      open
      onClose={onClose}
      title="Blokér udgivelse"
      footer={selected ? (
        <>
          {candidate ? null : <Button variant="ghost" onClick={() => setSelected(null)}>Skift udgivelse</Button>}
          <Button variant="ghost" onClick={onClose}>Fortryd</Button>
          <Button variant="primary" busy={mutation.isPending} disabled={!valid} onClick={() => mutation.mutate()}>Blokér</Button>
        </>
      ) : <Button variant="ghost" onClick={onClose}>Luk</Button>}
    >
      {selected ? (
        <div className="space-y-4">
          <div>
            <p className="break-all text-sm font-medium text-text">{selected.title}</p>
            <p className="mt-0.5 text-xs text-text-3">{candidateMeta(selected)}</p>
          </div>
          {isSeason ? (
            <label className="block text-sm">
              Omfang
              <select value={scope} onChange={(event) => setScope(event.target.value as "native_release" | "pack_release")} className={field}>
                <option value="native_release">Kun denne udgivelse hos {selected.indexerName.replace(/\s*\{DK\}\s*/i, "")}</option>
                <option value="pack_release">Hele sæsonpakken for denne sæson</option>
              </select>
            </label>
          ) : null}
          <label className="block text-sm">
            Varighed
            <select value={retention} onChange={(event) => setRetention(event.target.value as "30" | "90" | "")} className={field}>
              <option value="30">30 dage</option>
              <option value="90">90 dage</option>
              <option value="">Uden udløb (fjernes manuelt)</option>
            </select>
          </label>
          <label className="block text-sm">
            Begrundelse
            <input
              type="text"
              value={reason}
              maxLength={500}
              onChange={(event) => setReason(event.target.value)}
              placeholder="Fx forkerte undertekster eller defekt lydspor"
              className={field}
            />
            <span className="mt-1 block text-xs text-text-3">Mindst 3 tegn. Gemmes i blokeringslisten under Kilder.</span>
          </label>
        </div>
      ) : (
        <div className="space-y-3">
          <p>Vælg den udgivelse, du vil have Media Manager til at springe over.</p>
          <label className="block text-sm">
            Find udgivelse
            <input
              type="search"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
              placeholder="Titel eller indexer"
              className={field}
            />
          </label>
          {recent.isPending ? <ListSkeleton rows={4} /> : null}
          {recent.error ? <ErrorBox error={recent.error} retry={() => recent.refetch()} /> : null}
          {!recent.isPending && !recent.error && candidates.length === 0 ? (
            <Empty title={needle ? "Ingen udgivelser passer" : "Ingen udgivelser at blokere endnu"}>
              {needle ? "Prøv en anden søgning." : "Når Media Manager har set en udgivelse i et arbejde, kan du blokere den her."}
            </Empty>
          ) : null}
          {candidates.length > 0 ? (
            <ul className="max-h-72 divide-y divide-line overflow-y-auto rounded-xl border border-line" aria-label="Seneste udgivelser">
              {candidates.slice(0, 50).map((item) => {
                const choice: BlockableRelease = {
                  id: item.id, title: item.title, indexerName: item.indexer_name,
                  mediaTitle: item.media_title, mediaYear: item.media_year, variant: item.variant,
                }
                return (
                  <li key={item.id} className="flex flex-wrap items-start gap-2 px-3 py-2.5">
                    <div className="min-w-0 flex-1">
                      <p className="break-all text-sm font-medium text-text">{item.title}</p>
                      <p className="mt-0.5 text-xs text-text-3">{candidateMeta({ ...choice, sizeBytes: item.size_bytes, lastObservedAt: item.last_observed_at })}</p>
                    </div>
                    <Button className="h-8 text-xs" aria-label={`Vælg ${item.title}`} onClick={() => choose(choice)}>Vælg</Button>
                  </li>
                )
              })}
            </ul>
          ) : null}
          {candidates.length > 50 ? <p className="text-xs text-text-3">Viser de 50 nyeste af {candidates.length}. Skriv i feltet for at finde flere.</p> : null}
        </div>
      )}
    </Dialog>
  )
}
