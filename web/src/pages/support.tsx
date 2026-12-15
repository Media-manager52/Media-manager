import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Ban, CheckCircle2, MessageSquareWarning, Undo2 } from "lucide-react"
import { useState } from "react"

import { banRelease, loadReleaseBans, loadSupportTickets, resolveSupportTicket, unbanRelease, undoSupportAction, type APISupportTicket } from "@/api/client"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, Dialog, Empty, ErrorBox, ListSkeleton, PageHeader, Segmented } from "@/components/ui"
import { formatDateTime, formatRelative } from "@/format"
import { errorMessage, supportActionStatusLabel, supportActionStatusTone } from "@/i18n"
import { supportActionUndoable, supportAdvice, supportCategoryLabels, supportFacts } from "@/lib/support"

type Filter = "open" | "resolved" | ""

function TicketCard({ ticket }: { ticket: APISupportTicket }) {
  const toast = useToast()
  const client = useQueryClient()
  const [reply, setReply] = useState(ticket.reply)
  const [banOpen, setBanOpen] = useState(false)
  const resolve = useMutation({
    mutationFn: () => resolveSupportTicket(ticket.id, reply.trim()),
    onSuccess: () => {
      toast("good", `${ticket.viewer}s sag er markeret som løst.`)
      void client.invalidateQueries({ queryKey: ["support"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const release = typeof ticket.telemetry?.release === "string" ? ticket.telemetry.release : ""
  const ban = useMutation({
    mutationFn: () => banRelease(release, `Fejlrapport: ${supportCategoryLabels[ticket.category]}`),
    onSuccess: () => {
      setBanOpen(false)
      toast("good", "Udgivelsen er spærret. Nuvio viser den ikke mere for nogen.")
      void client.invalidateQueries({ queryKey: ["release-bans"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const undo = useMutation({
    mutationFn: (actionID: string) => undoSupportAction(ticket.id, actionID),
    onSuccess: () => {
      toast("good", "Handlingen er fortrudt.")
      void client.invalidateQueries({ queryKey: ["support"] })
      void client.invalidateQueries({ queryKey: ["release-bans"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  const episode = ticket.season || ticket.episode ? ` · S${ticket.season ?? 0}E${ticket.episode ?? 0}` : ""
  const facts = supportFacts(ticket)
  return (
    <Card as="article">
      <div className="space-y-3 p-5" aria-label={`${ticket.viewer}: ${ticket.title}`}>
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div>
            <h2 className="text-base font-semibold">{ticket.title}{episode}</h2>
            <p className="text-sm text-text-2">{ticket.viewer || "Fælles link"} · {ticket.profile === "kids" ? "Børn/Unge" : "Voksen"} · <span title={formatDateTime(ticket.created_at)}>{formatRelative(ticket.created_at)}</span></p>
          </div>
          {ticket.status === "open" ? <Badge tone="warn">Åben</Badge> : <Badge tone="good">Løst</Badge>}
        </div>
        <p className="font-medium">{supportCategoryLabels[ticket.category]}{ticket.message ? <span className="font-normal text-text-2"> — “{ticket.message}”</span> : null}</p>
        <p className="rounded-lg bg-surface-2 px-3 py-2 text-sm text-text-2">{supportAdvice[ticket.category]}</p>
        {(ticket.actions ?? []).length > 0 ? (
          <div className="rounded-lg border border-line p-3" aria-label={`Automatiske handlinger for ${ticket.title}`}>
            <h3 className="text-sm font-semibold">Automatiske handlinger</h3>
            <ul className="mt-2 space-y-2">
              {(ticket.actions ?? []).map((action) => (
                <li key={action.id} className="flex flex-wrap items-start justify-between gap-2 text-sm">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge tone={supportActionStatusTone(action.status)}>{supportActionStatusLabel(action.status)}</Badge>
                      {action.release ? <span className="break-all font-mono text-xs text-text-2">{action.release}</span> : null}
                    </div>
                    {action.detail ? <p className="text-text-2">{action.detail}</p> : null}
                  </div>
                  {supportActionUndoable(action) ? (
                    <Button
                      variant="ghost"
                      className="h-8 text-xs"
                      busy={undo.isPending && undo.variables === action.id}
                      onClick={() => undo.mutate(action.id)}
                      aria-label={`Fortryd automatisk handling for ${action.release || ticket.title}`}
                    >
                      <Undo2 aria-hidden className="size-3.5" />Fortryd
                    </Button>
                  ) : null}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {facts.length > 0 ? (
          <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[max-content_1fr]">
            {facts.map(([label, value]) => (
              <div key={label} className="contents">
                <dt className="text-text-3">{label}</dt>
                <dd className="break-all">{value}</dd>
              </div>
            ))}
          </dl>
        ) : null}
        <label className="block text-sm font-medium">
          Svar til {ticket.viewer || "personen"} (vises på deres egen side)
          <textarea value={reply} onChange={(event) => setReply(event.target.value)} maxLength={500} rows={2} className="mt-1 w-full rounded-lg border border-line bg-surface px-3 py-2 text-sm" placeholder="Fx: Rettet, prøv igen – nu er der en dansk udgave." />
        </label>
        <div className="flex flex-wrap gap-2">
          <Button variant="primary" busy={resolve.isPending} onClick={() => resolve.mutate()}>
            <CheckCircle2 aria-hidden className="size-4" />
            {ticket.status === "open" ? "Marker som løst" : "Opdatér svar"}
          </Button>
          {release ? (
            <Button
              className="text-bad"
              onClick={() => setBanOpen(true)}
              title="Udgivelsen vises ikke mere i Nuvio for nogen, heller ikke fra andre indexere. Kan fjernes igen nederst på siden."
            >
              <Ban aria-hidden className="size-4" />Spær udgivelsen i Nuvio
            </Button>
          ) : null}
        </div>
        {release ? (
          <Dialog
            open={banOpen}
            onClose={() => { if (!ban.isPending) setBanOpen(false) }}
            title="Spær udgivelsen i Nuvio for alle?"
            footer={
              <>
                <Button variant="ghost" disabled={ban.isPending} onClick={() => setBanOpen(false)}>Fortryd</Button>
                <Button variant="danger" busy={ban.isPending} onClick={() => ban.mutate()}>Spær udgivelsen</Button>
              </>
            }
          >
            <div className="space-y-3">
              <p className="break-all font-mono text-xs text-text">{release}</p>
              <p>Den vises ikke mere for nogen, heller ikke fra andre indexere. Du kan fjerne spærringen igen nederst på siden.</p>
            </div>
          </Dialog>
        ) : null}
      </div>
    </Card>
  )
}

export function SupportPage() {
  const [filter, setFilter] = useState<Filter>("open")
  const tickets = useQuery({ queryKey: ["support", filter], queryFn: ({ signal }) => loadSupportTickets(filter, signal), refetchInterval: 60_000 })
  return (
    <div className="space-y-6">
      <PageHeader title="Fejlrapporter" description="Problemer, som folk har sendt fra deres egen side (Min side). Hver rapport har detaljerne fra afspilningen med." />
      <Segmented label="Vis" value={filter} onChange={setFilter} options={[{ value: "open", label: "Åbne" }, { value: "resolved", label: "Løste" }, { value: "", label: "Alle" }]} />
      {tickets.error ? <ErrorBox error={tickets.error} retry={() => tickets.refetch()} /> : null}
      {tickets.isPending ? <Card><ListSkeleton rows={3} /></Card> : null}
      {tickets.data && tickets.data.length === 0 ? (
        <Card>
          <Empty title={filter === "open" ? "Ingen åbne rapporter" : "Ingen rapporter"} icon={<MessageSquareWarning className="size-8" />}>
            Når nogen trykker "Rapportér et problem" ud for en titel på deres egen side, kommer det her.
          </Empty>
        </Card>
      ) : null}
      <div className="grid gap-4 xl:grid-cols-2">
        {(tickets.data ?? []).map((ticket) => <TicketCard key={ticket.id} ticket={ticket} />)}
      </div>
      <ReleaseBans />
    </div>
  )
}

/** The releases banned from Nuvio, with a way to lift a ban. */
function ReleaseBans() {
  const toast = useToast()
  const client = useQueryClient()
  const bans = useQuery({ queryKey: ["release-bans"], queryFn: ({ signal }) => loadReleaseBans(signal) })
  const lift = useMutation({
    mutationFn: (key: string) => unbanRelease(key),
    onSuccess: () => {
      toast("good", "Spærringen er fjernet.")
      void client.invalidateQueries({ queryKey: ["release-bans"] })
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  if (!bans.data || bans.data.length === 0) return null
  return (
    <Card>
      <div className="p-5 pb-2">
        <h2 className="font-semibold">Spærrede udgivelser</h2>
        <p className="text-sm text-text-2">Vises ikke i Nuvio for nogen, uanset indexer. En spærring fra en fejlrapport gælder kun den titel, rapporten gjaldt.</p>
      </div>
      <ul className="divide-y divide-line" aria-label="Spærrede udgivelser">
        {bans.data.map((ban) => (
          <li key={ban.key} className="flex flex-wrap items-center justify-between gap-3 px-5 py-2 text-sm">
            <span className="min-w-0"><span className="block break-all font-mono text-xs">{ban.release}</span><span className="text-xs text-text-3">{ban.reason || "Spærret"}{ban.scope ? ` · Kun for ${ban.scope.title || ban.scope.imdb || ban.scope.kind}` : ""} · {formatRelative(ban.created_at)}</span></span>
            <Button variant="ghost" className="h-8 text-xs" busy={lift.isPending && lift.variables === ban.key} onClick={() => lift.mutate(ban.key)} aria-label={`Fjern spærring af ${ban.release}`}><Undo2 aria-hidden className="size-3.5" />Fjern spærring</Button>
          </li>
        ))}
      </ul>
    </Card>
  )
}
