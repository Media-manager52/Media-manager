import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useState } from "react"

import { loadLibraryRoots, runWorkflowAction, type APIWorkflow, type APIWorkflowAction } from "@/api/client"
import { useToast } from "@/components/toast"
import { Badge, Button, cx, Dialog } from "@/components/ui"
import { actionLabel, errorMessage } from "@/i18n"
import { actionReasonText } from "@/lib/action-reasons"
import { actionOrder as order } from "@/lib/bulk-actions"
import { invalidateWorkflowMutation } from "@/lib/cache"


/**
 * Renders the owner actions the server lists for a workflow. The server
 * decides what applies; the UI only asks for confirmation and sends exactly
 * the described request. Unavailable actions are hidden unless `showUnavailable`.
 */
export function WorkflowActions({ workflow, showUnavailable = false, compact = false }: { workflow: APIWorkflow; showUnavailable?: boolean; compact?: boolean }) {
  const actions = [...(workflow.available_actions ?? [])]
    .filter((action) => action.available || showUnavailable)
    .sort((a, b) => (order.indexOf(a.action) + 1 || 99) - (order.indexOf(b.action) + 1 || 99))
  const [pending, setPending] = useState<APIWorkflowAction | null>(null)
  if (actions.length === 0) return null
  return (
    <>
      <div className="flex flex-wrap gap-2">
        {actions.map((action) => {
          const { label } = actionLabel(action.action)
          return (
            <Button
              key={action.action}
              variant={action.action === "cancel" ? "ghost" : action.available && actions[0] === action ? "primary" : "secondary"}
              disabled={!action.available}
              title={action.available ? actionLabel(action.action).help : actionReasonText(action.reason)}
              onClick={() => setPending(action)}
              className={compact ? "h-10 px-3 text-xs sm:h-8" : undefined}
            >
              {label}
            </Button>
          )
        })}
      </div>
      {showUnavailable ? (
        <ul className="mt-3 space-y-1 text-xs text-text-3">
          {actions.filter((action) => !action.available && action.reason).map((action) => (
            <li key={action.action}><span className="font-medium text-text-2">{actionLabel(action.action).label}:</span> {actionReasonText(action.reason)}</li>
          ))}
        </ul>
      ) : null}
      {pending ? <ConfirmAction action={pending} workflow={workflow} onClose={() => setPending(null)} /> : null}
    </>
  )
}

function ConfirmAction({ action, workflow, onClose }: { action: APIWorkflowAction; workflow: APIWorkflow; onClose: () => void }) {
  const queryClient = useQueryClient()
  const toast = useToast()
  const [phrase, setPhrase] = useState("")
  const [rootChoice, setRootChoice] = useState("")
  const { label, help } = actionLabel(action.action)
  const relocating = action.action === "relocate_links"
  const roots = useQuery({ queryKey: ["settings", "roots"], queryFn: ({ signal }) => loadLibraryRoots(signal), enabled: relocating })
  const edition = workflow.edition ?? "standard"
  const matchingRoots = (roots.data ?? [])
    .filter((root) => root.enabled && root.media_kind === workflow.media_kind && (root.edition ?? "standard") === edition)
    .sort((a, b) => a.name.localeCompare(b.name, "da"))
  const targets = matchingRoots.filter((root) => root.id !== workflow.root_id)
  const target = targets.find((root) => root.id === rootChoice)
  const mutation = useMutation({
    mutationFn: () => runWorkflowAction(action, relocating ? { root_id: rootChoice } : action.confirmation ? { [confirmationField(action)]: phrase } : undefined),
    onSuccess: async () => {
      toast("good", relocating
        ? `${workflow.title} er flyttet til ${target?.name ?? "den nye mappe"}.`
        : action.action === "cancel" ? `Arbejdet for ${workflow.title} er annulleret.` : `${label}: sat i gang for ${workflow.title}.`)
      onClose()
      await invalidateWorkflowMutation(queryClient)
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const needsPhrase = Boolean(action.confirmation)
  const note = actionReasonText(action.note)
  const blocked = relocating && !rootChoice
  return (
    <Dialog
      open
      onClose={() => { if (!mutation.isPending) onClose() }}
      title={`${label} – ${workflow.title}`}
      footer={
        <>
          <Button variant="ghost" disabled={mutation.isPending} onClick={onClose}>Fortryd</Button>
          <Button
            variant={action.action === "cancel" || action.effect === "destructive" ? "danger" : "primary"}
            busy={mutation.isPending}
            disabled={blocked || (needsPhrase && phrase !== action.confirmation)}
            onClick={() => mutation.mutate()}
          >
            {label}
          </Button>
        </>
      }
    >
      <p>{help}</p>
      {action.effect === "provider" ? <p className="mt-2 text-text-3">Dette kontakter en ekstern tjeneste og tæller med i dagens grænser.</p> : null}
      {note ? <p className="mt-2 text-text-3">{note}</p> : null}
      {relocating ? (
        <div className="mt-4 space-y-2">
          <p>Vælg den biblioteksmappe, filen skal ligge i.</p>
          {roots.isPending ? <p className="text-text-3">Henter biblioteksmapper…</p> : null}
          {roots.error ? <p role="alert" className="text-bad">Kunne ikke hente biblioteksmapperne. Prøv igen.</p> : null}
          {!roots.isPending && !roots.error && targets.length === 0 ? <p role="alert" className="text-warn">Der er ingen anden aktiv biblioteksmappe af samme slags og udgave at flytte til.</p> : null}
          <div role="radiogroup" aria-label="Biblioteksmappe" className="max-h-64 space-y-1 overflow-y-auto">
            {matchingRoots.map((root) => {
              const current = root.id === workflow.root_id
              return (
                <label key={root.id} className={cx("flex cursor-pointer items-center gap-3 rounded-lg border px-3 py-2", rootChoice === root.id ? "border-accent bg-accent-soft" : "border-line", current && "cursor-default bg-surface-2")}>
                  <input type="radio" name="relocate-root" value={root.id} checked={rootChoice === root.id} disabled={current} onChange={() => setRootChoice(root.id)} className="size-4" />
                  <span className="min-w-0 flex-1">
                    <span className="font-medium text-text">{root.name}</span>
                    <span className="block break-all text-xs text-text-3">{root.plex_visible_root || root.destination_root}</span>
                  </span>
                  {root.edition === "4k" ? <Badge tone="info">4K</Badge> : null}
                  {current ? <Badge>Her nu</Badge> : null}
                </label>
              )
            })}
          </div>
        </div>
      ) : null}
      {needsPhrase ? (
        <label className="mt-4 block">
          <span className="text-text">Skriv <code className="rounded bg-surface-3 px-1 py-0.5 text-xs">{action.confirmation}</code> for at bekræfte</span>
          <input value={phrase} onChange={(event) => setPhrase(event.target.value)} className="mt-2 h-9 w-full rounded-lg border border-line bg-surface px-3 text-text" autoComplete="off" />
        </label>
      ) : null}
      {mutation.error ? <div role="alert" className="mt-4 rounded-xl border border-bad/25 bg-bad-soft p-3 text-[13px] leading-relaxed text-bad">{errorMessage(mutation.error)}</div> : null}
    </Dialog>
  )
}

function confirmationField(action: APIWorkflowAction): string {
  return action.action === "search" ? "adopted_replacement_confirmation" : "confirmation"
}
