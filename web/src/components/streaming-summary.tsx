import { useQuery } from "@tanstack/react-query"
import { ChevronRight } from "lucide-react"
import { Link } from "react-router"

import { loadPlayback, loadReadiness, loadSupportTickets } from "@/api/client"
import { MoreLink } from "@/components/overview-ui"
import { Card, CardHeader, ErrorBox, Skeleton } from "@/components/ui"
import { formatNumber, formatRelative } from "@/format"
import { summarizePlaybackShield, summarizeStreaming, type StreamingDay } from "@/lib/streaming-summary"

function Sparkline({ days }: { days: StreamingDay[] }) {
  const width = 112
  const height = 32
  const padding = 3
  const max = Math.max(1, ...days.map((day) => day.plays))
  const step = days.length > 1 ? (width - padding * 2) / (days.length - 1) : 0
  const points = days.map((day, index) => {
    const x = padding + index * step
    const y = height - padding - (day.plays / max) * (height - padding * 2)
    return `${x},${y}`
  }).join(" ")
  const spoken = days.map((day) => `${day.label}: ${day.plays}`).join(", ")
  return (
    <svg viewBox={`0 0 ${width} ${height}`} className="h-10 w-28 shrink-0 text-accent-strong" role="img" aria-label={`Afspilninger de sidste 7 dage. ${spoken}`}>
      <line x1={padding} x2={width - padding} y1={height - padding} y2={height - padding} stroke="currentColor" strokeOpacity="0.18" />
      {days.length > 0 ? <polyline points={points} fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" /> : null}
    </svg>
  )
}

function Metric({ label, value, unit }: { label: string; value: string; unit: string }) {
  return (
    <div className="min-w-0 rounded-xl border border-line bg-surface-2/50 p-4">
      <div className="text-xs font-medium text-text-2">{label}</div>
      <div className="mt-2 flex items-baseline gap-1.5">
        <span className="tabular text-3xl font-semibold leading-none tracking-tight">{value}</span>
        <span className="text-xs text-text-3">{unit}</span>
      </div>
    </div>
  )
}

function Row({ to, label, value, detail }: { to: string; label: string; value: string; detail: string }) {
  return (
    <li>
      <Link to={to} className="flex min-h-10 items-center justify-between gap-4 px-6 py-4 transition-colors hover:bg-surface-2/60">
        <span className="min-w-0">
          <span className="block text-sm font-semibold">{label}</span>
          <span className="mt-0.5 block text-xs text-text-3">{detail}</span>
        </span>
        <span className="flex min-w-0 max-w-[58%] shrink-0 items-center gap-2 text-right text-sm font-semibold text-text-2">
          <span className="min-w-0 break-words">{value}</span>
          <ChevronRight aria-hidden className="size-4 shrink-0 text-text-3" />
        </span>
      </Link>
    </li>
  )
}

/** A compact view of Nuvio and Stremio even when nobody is playing right now. */
export function StreamingSummaryCard() {
  const playback = useQuery({ queryKey: ["playback", 7], queryFn: ({ signal }) => loadPlayback(7, signal), refetchInterval: 60_000 })
  const readiness = useQuery({ queryKey: ["readiness"], queryFn: ({ signal }) => loadReadiness(signal), refetchInterval: 300_000 })
  const reports = useQuery({ queryKey: ["support", "open"], queryFn: ({ signal }) => loadSupportTickets("open", signal), refetchInterval: 60_000 })
  const pending = playback.isPending || readiness.isPending || reports.isPending
  const error = playback.error ?? readiness.error ?? reports.error
  const summary = playback.data ? summarizeStreaming(playback.data.history, readiness.data ?? []) : null
  const shield = summarizePlaybackShield(playback.data?.shield)
  const coverage = summary?.coverage.map((entry) => `${entry.label} ${entry.percent === null ? "ikke målt" : `${entry.percent} %`}`).join(" · ")
  const openReports = reports.data?.length
  const latestReport = reports.data?.at(0)

  return (
    <Card>
      <CardHeader
        title="Nuvio og Stremio"
        description="Hvad der er set, og hvad der er klar – også når ingen ser noget lige nu."
        action={<MoreLink to="/afspilning">Se afspilning</MoreLink>}
      />
      {error ? <div className="px-6 pt-5"><ErrorBox error={error} retry={() => { void playback.refetch(); void readiness.refetch(); void reports.refetch() }} /></div> : null}
      {pending ? (
        <div className="grid gap-4 p-6 md:grid-cols-2">
          <Skeleton className="h-32 rounded-xl" />
          <Skeleton className="h-32 rounded-xl" />
        </div>
      ) : (
        <div className="grid md:grid-cols-[minmax(0,0.9fr)_minmax(0,1.1fr)]">
          <div className="p-6 md:border-r md:border-line">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div className="grid flex-1 grid-cols-2 gap-3">
                <Metric label="I dag" value={summary ? formatNumber(summary.today) : "–"} unit={summary?.today === 1 ? "afspilning" : "afspilninger"} />
                <Metric label="Sidste 7 dage" value={summary ? formatNumber(summary.lastSevenDays) : "–"} unit={summary?.lastSevenDays === 1 ? "afspilning" : "afspilninger"} />
              </div>
              {summary ? <Sparkline days={summary.days} /> : null}
            </div>
            <div className="mt-4 border-t border-line pt-3 text-sm">
              <div className="text-xs font-medium text-text-2">Senest set</div>
              {summary?.latest ? (
                <div className="mt-1 flex flex-wrap items-baseline gap-x-1.5">
                  <span className="font-medium">{summary.latest.viewer}</span>
                  <span className="text-text-2">{summary.latest.title}</span>
                  <span className="text-xs text-text-3">· {formatRelative(summary.latest.at)}</span>
                </div>
              ) : <p className="mt-1 text-text-2">{summary ? "Ingen afspilninger endnu." : "Kan ikke vises lige nu."}</p>}
            </div>
          </div>
          <ul className="divide-y divide-line border-t border-line md:border-t-0">
            <Row
              to="/klargoering"
              label="Klargøring"
              value={coverage || (readiness.data ? "Ingen profiler" : "Kan ikke vises")}
              detail="Film på forsiden, der kan starte uden ventetid."
            />
            <Row
              to="/fejlrapporter"
              label="Fejlrapporter"
              value={openReports === undefined ? "Kan ikke vises" : openReports === 0 ? "Ingen åbne" : openReports === 1 ? "1 åben" : `${formatNumber(openReports)} åbne`}
              detail={latestReport ? `Senest fra ${latestReport.viewer}: ${latestReport.title}` : "Personer kan rapportere et problem fra Min side."}
            />
            <Row
              to="/indstillinger/stremio"
              label="Afspilningsskjold"
              value={shield.label}
              detail={shield.detail}
            />
          </ul>
        </div>
      )}
    </Card>
  )
}
