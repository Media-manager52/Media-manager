import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Ban, CheckCircle2, MessageSquareWarning, Undo2 } from "lucide-react"
import { useState } from "react"
import { useSearchParams } from "react-router"

import { banRelease, loadReleaseBans, loadSupportTickets, resolveSupportTicket, unbanRelease, undoSupportAction, type APISupportCategory, type APISupportTicket } from "@/api/client"
import { useToast } from "@/components/toast"
import { Badge, Button, Card, cx, Dialog, Empty, ErrorBox, ListSkeleton, PageHeader, SearchField, Segmented } from "@/components/ui"
import { formatDateTime, formatRelative } from "@/format"
import { errorMessage, supportActionStatusLabel, supportActionStatusTone } from "@/i18n"
import { filterSupportTickets, isSupportCategory, supportActionUndoable, supportAdvice, supportCategoriesIn, supportCategoryLabels, supportFacts } from "@/lib/support"

type Filter = "open" | "resolved" | ""

function Avatar({ name }: { name: string }) {
  const initials = name.replace(/[^\p{L}\s]/gu, " ").split(/\s+/).filter(Boolean).slice(0, 2).map((word) => word[0]).join("").toUpperCase() || "?"
  return (
    <span aria-hidden className="inline-flex size-6 shrink-0 items-center justify-center rounded-full bg-accent-soft text-[10px] font-bold tracking-wide text-accent-strong">
      {initials}
    </span>
  )
}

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
  const viewer = ticket.viewer || "Fælles link"
  const episode = ticket.season || ticket.episode ? ` · S${ticket.season ?? 0}E${ticket.episode ?? 0}` : ""
  const facts = supportFacts(ticket).filter(([label]) => label !== "Udgivelse")
  return (
    <Card as="article">
      <div className="flex flex-col gap-3.5 p-5 sm:px-[22px]" aria-label={`${ticket.viewer}: ${ticket.title}`}>
        <div className="flex items-start justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2 text-xs text-text-2">
            <Avatar name={viewer} />
            <strong className="font-semibold text-text">{viewer}</strong>
            <span>· {ticket.profile === "kids" ? "Børn/Unge" : "Voksen"}</span>
            <span>· <span title={formatDateTime(ticket.created_at)}>{formatRelative(ticket.created_at)}</span></span>
          </div>
          {ticket.status === "open" ? <Badge tone="warn">Åben</Badge> : <Badge tone="good">Løst</Badge>}
        </div>
        <div>
          <h2 className="text-2xl font-normal leading-tight tracking-tight" style={{ fontFamily: "var(--serif, 'Instrument Serif', Georgia, serif)" }}>
            {ticket.title}{episode ? <span className="ml-1 align-middle font-sans text-base text-text-2">{episode}</span> : null}
          </h2>
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <Badge tone="info"><MessageSquareWarning aria-hidden className="size-3" />{supportCategoryLabels[ticket.category]}</Badge>
          </div>
        </div>
        {ticket.message ? <p className="border-l-2 border-line pl-3 text-sm italic text-text-2">“{ticket.message}”</p> : null}
        {facts.length > 0 ? (
          <dl className="grid grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-3">
            {facts.map(([label, value]) => (
              <div key={label} className="min-w-0">
                <dt className="text-[10.5px] font-semibold uppercase tracking-wider text-text-3">{label}</dt>
                <dd className="mt-0.5 break-words text-xs font-medium sm:text-[12.5px]">{value}</dd>
              </div>
            ))}
          </dl>
        ) : null}
        {(ticket.actions ?? []).length > 0 ? (
          <div className="flex flex-col gap-2.5 rounded-xl border border-line px-3.5 py-3" aria-label={`Automatiske handlinger for ${ticket.title}`}>
            <h3 className="text-[11px] font-semibold uppercase tracking-wider text-text-3">Automatiske handlinger</h3>
            <ul className="space-y-2.5">
              {(ticket.actions ?? []).map((action) => (
                <li key={action.id} className="flex flex-wrap items-start justify-between gap-2.5 text-[12.5px]">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge tone={supportActionStatusTone(action.status)}>{supportActionStatusLabel(action.status)}</Badge>
                      {action.release ? <span className="break-all font-mono text-[11px] text-text-2">{action.release}</span> : null}
                    </div>
                    {action.detail ? <p className="text-xs text-text-2">{action.detail}</p> : null}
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
        <p className={cx("rounded-xl px-3.5 py-3 text-[12.5px] leading-relaxed", ticket.status === "open" ? "bg-surface-2 text-text-2" : "bg-good-soft text-good")}>
          {supportAdvice[ticket.category]}
        </p>
        <label className="flex flex-col gap-1.5 text-xs font-semibold text-text-2">
          Svar til {ticket.viewer || "personen"} (vises på deres egen side)
          <textarea value={reply} onChange={(event) => setReply(event.target.value)} maxLength={500} rows={2} className="w-full rounded-xl border border-line bg-surface px-3 py-2 text-sm font-normal text-text placeholder:text-text-3" placeholder="Fx: Rettet, prøv igen – nu er der en dansk udgave." />
        </label>
        {release ? <p className="break-words font-mono text-[11px] text-text-2">Udgivelse: {release}</p> : null}
        <div className="flex flex-wrap items-center gap-2 border-t border-line pt-3">
          <Button variant="primary" busy={resolve.isPending} onClick={() => resolve.mutate()}>
            <CheckCircle2 aria-hidden className="size-4" />
            {ticket.status === "open" ? "Marker som løst" : "Opdatér svar"}
          </Button>
          {release ? (
            <Button
              variant="secondary"
              className="border-bad/30 text-bad hover:bg-bad-soft"
              onClick={() => setBanOpen(true)}
              title="Udgivelsen vises ikke mere i Nuvio for nogen, heller ikke fra andre indexere. Kan fjernes igen nederst på siden."
            >
              <Ban aria-hidden className="size-4" />Spær udgivelsen i Nuvio
            </Button>
          ) : null}
          <span className="ml-auto text-xs text-text-3">Oprettet {formatDateTime(ticket.created_at)}</span>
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
              {ban.error ? <div role="alert" className="rounded-xl border border-bad/25 bg-bad-soft p-3 text-[13px] text-bad">{errorMessage(ban.error)}</div> : null}
            </div>
          </Dialog>
        ) : null}
      </div>
    </Card>
  )
}

export function SupportPage() {
  const [filter, setFilter] = useState<Filter>("open")
  const [params, setParams] = useSearchParams()
  const query = params.get("q") ?? ""
  const rawType = params.get("type") ?? ""
  const category: APISupportCategory | "" = isSupportCategory(rawType) ? rawType : ""
  const tickets = useQuery({ queryKey: ["support", filter], queryFn: ({ signal }) => loadSupportTickets(filter, signal), refetchInterval: 60_000 })
  const allTickets = useQuery({ queryKey: ["support", "all"], queryFn: ({ signal }) => loadSupportTickets("", signal), refetchInterval: 60_000 })
  const counts = allTickets.data ? {
    open: allTickets.data.filter((ticket) => ticket.status === "open").length,
    resolved: allTickets.data.filter((ticket) => ticket.status === "resolved").length,
    all: allTickets.data.length,
  } : undefined
  const list = tickets.data ?? []
  const visible = filterSupportTickets(list, { query, category })
  const presentCategories = supportCategoriesIn(allTickets.data ?? list)
  const typeOptions = category && !presentCategories.includes(category) ? [category, ...presentCategories] : presentCategories
  const updateParam = (key: string, value: string) => {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }
  const clearFilters = () => {
    const next = new URLSearchParams(params)
    next.delete("q")
    next.delete("type")
    setParams(next, { replace: true })
  }
  const hasFilters = query.trim().length > 0 || category !== ""
  return (
    <div className="space-y-6">
      <PageHeader eyebrow="Fra seerne" title="Fejlrapporter" description="Problemer, som folk har sendt fra deres egen side (Min side). Hver rapport har detaljerne fra afspilningen med." />
      <div className="flex flex-wrap items-center gap-3">
        <Segmented
          label="Vis"
          value={filter}
          onChange={setFilter}
          options={[
            { value: "open", label: "Åbne", count: counts?.open },
            { value: "resolved", label: "Løste", count: counts?.resolved },
            { value: "", label: "Alle", count: counts?.all },
          ]}
        />
        <SearchField value={query} onChange={(value) => updateParam("q", value)} placeholder="Søg i tekst og navn" label="Søg i rapporter" />
        <label className="flex items-center gap-2 text-sm text-text-2">
          Type
          <select aria-label="Type" value={category} onChange={(event) => updateParam("type", event.target.value)} className="h-10 max-w-56 rounded-lg border border-line bg-surface px-2 text-text">
            <option value="">Alle</option>
            {typeOptions.map((value) => <option key={value} value={value}>{supportCategoryLabels[value]}</option>)}
          </select>
        </label>
      </div>
      {tickets.data ? <p className="text-sm text-text-2" aria-live="polite">{visible.length} af {list.length} rapporter</p> : null}
      {tickets.error ? <ErrorBox error={tickets.error} retry={() => tickets.refetch()} /> : null}
      {allTickets.error ? <ErrorBox error={allTickets.error} retry={() => allTickets.refetch()} /> : null}
      {tickets.isPending ? <Card><ListSkeleton rows={3} /></Card> : null}
      {tickets.data && visible.length === 0 ? (
        <Card>
          {list.length === 0 && !hasFilters ? (
            <Empty title={filter === "open" ? "Ingen åbne rapporter" : "Ingen rapporter"} icon={<MessageSquareWarning className="size-8" />}>
              Når nogen trykker "Rapportér et problem" ud for en titel på deres egen side, kommer det her.
            </Empty>
          ) : (
            <Empty title="Ingen rapporter matcher" icon={<MessageSquareWarning className="size-8" />}>
              <div className="mt-3"><Button onClick={clearFilters}>Nulstil</Button></div>
            </Empty>
          )}
        </Card>
      ) : null}
      <div className="grid items-start gap-4 xl:grid-cols-2 xl:gap-[18px]">
        {visible.map((ticket) => <TicketCard key={ticket.id} ticket={ticket} />)}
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
  return (
    <Card>
      <div className="border-b border-line px-5 py-4">
        <h2 className="flex items-center gap-2 text-base font-semibold"><Ban aria-hidden className="size-4" />Spærrede udgivelser</h2>
        <p className="mt-0.5 text-sm text-text-2">Vises ikke i Nuvio for nogen, uanset indexer. En spærring fra en fejlrapport gælder kun den titel, rapporten gjaldt.</p>
      </div>
      {bans.isPending ? <ListSkeleton rows={2} /> : null}
      {bans.error ? <div className="p-5"><ErrorBox error={bans.error} retry={() => bans.refetch()} /></div> : null}
      {bans.data && bans.data.length > 0 ? (
        <ul className="divide-y divide-line" aria-label="Spærrede udgivelser">
          {bans.data.map((ban) => (
            <li key={ban.key} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3 text-sm">
              <span className="min-w-0">
                <span className="block break-all font-mono text-xs text-text">{ban.release}</span>
                <span className="mt-0.5 block text-xs text-text-3">{ban.reason || "Spærret"}{ban.scope ? ` · Kun for ${ban.scope.title || ban.scope.imdb || ban.scope.kind}` : ""} · {formatRelative(ban.created_at)}</span>
              </span>
              <Button variant="ghost" className="h-8 text-xs" busy={lift.isPending && lift.variables === ban.key} onClick={() => lift.mutate(ban.key)} aria-label={`Fjern spærring af ${ban.release}`}><Undo2 aria-hidden className="size-3.5" />Fjern spærring</Button>
            </li>
          ))}
        </ul>
      ) : null}
      {bans.data && bans.data.length === 0 ? (
        <Empty title="Ingen spærrede udgivelser" icon={<CheckCircle2 className="size-8 text-good" />}>
          Spær en udgivelse fra en fejlrapport, så skjules den for alle.
        </Empty>
      ) : null}
    </Card>
  )
}
