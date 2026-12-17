import { useQuery } from "@tanstack/react-query"
import { ChevronRight } from "lucide-react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import { loadPlayback, loadReadiness, loadSupportTickets } from "@/api/client"
import { MoreLink } from "@/components/overview-ui"
import { Card, CardHeader, ErrorBox } from "@/components/ui"
import { formatNumber, formatRelative } from "@/format"
import { summarizePlaybackShield, summarizeStreaming, type StreamingDay } from "@/lib/streaming-summary"

function Sparkline({ days }: { days: StreamingDay[] }) {
  const width = 160
  const height = 36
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
    <svg viewBox={`0 0 ${width} ${height}`} className="h-10 w-full max-w-[220px] text-accent-strong" role="img" aria-label={`Afspilninger de sidste 7 dage. ${spoken}`}>
      <line x1={padding} x2={width - padding} y1={height - padding} y2={height - padding} stroke="currentColor" strokeOpacity="0.18" />
      {days.length > 0 ? <polyline points={points} fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" /> : null}
    </svg>
  )
}

function Metric({ label, value, unit, loading }: { label: string; value: ReactNode; unit: string; loading?: boolean }) {
  return (
    <div data-testid="streaming-metric" className="min-w-0 rounded-xl border border-line bg-surface-2/50 p-3 sm:p-4">
      <div className="break-words text-xs font-medium leading-snug text-text-2">{label}</div>
      <div className="mt-2 flex min-w-0 flex-col gap-1">
        {loading ? (
          <span aria-hidden className="block h-7 w-12 animate-pulse rounded-[8px] bg-surface-3" />
        ) : (
          <span className="tabular min-w-0 break-words text-2xl font-semibold leading-none tracking-tight sm:text-3xl">{value}</span>
        )}
        <span className="min-w-0 break-words text-xs leading-snug text-text-3">{unit}</span>
      </div>
    </div>
  )
}

function Row({ to, label, value, detail }: { to: string; label: string; value: string; detail: string }) {
  return (
    <li>
      <Link to={to} className="flex min-h-10 flex-col gap-1.5 px-4 py-4 transition-colors hover:bg-surface-2/60 sm:flex-row sm:items-center sm:justify-between sm:gap-4 sm:px-6">
        <span className="min-w-0">
          <span className="block text-sm font-semibold">{label}</span>
          <span className="mt-0.5 block break-words text-xs leading-relaxed text-text-3">{detail}</span>
        </span>
        <span className="flex min-w-0 items-center gap-2 text-sm font-semibold text-text-2 sm:max-w-[58%] sm:shrink-0 sm:justify-end sm:text-right">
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
  const errors = [playback.error, readiness.error, reports.error].filter(Boolean)
  const summary = playback.data ? summarizeStreaming(playback.data.history, readiness.data ?? []) : null
  const shield = summarizePlaybackShield(playback.data?.shield)
  const coverage = readiness.data
    ? summary?.coverage.map((entry) => `${entry.label} ${entry.percent === null ? "ikke målt" : `${entry.percent} %`}`).join(" · ") || "Ingen profiler"
    : "Kan ikke vises"
  const openReports = reports.data?.length
  const latestReport = reports.data?.at(0)
  const reportsValue = reports.isPending
    ? "Henter…"
    : reports.error
      ? "Kan ikke vises"
      : openReports === undefined
        ? "Kan ikke vises"
        : openReports === 0 ? "Ingen åbne" : openReports === 1 ? "1 åben" : `${formatNumber(openReports)} åbne`
  const readinessValue = readiness.isPending ? "Henter…" : coverage

  return (
    <Card>
      <CardHeader
        title="Nuvio og Stremio"
        description="Hvad der er set, og hvad der er klar – også når ingen ser noget lige nu."
        action={<MoreLink to="/afspilning">Se afspilning</MoreLink>}
      />
      {errors.length > 0 ? (
        <div className="px-4 pt-5 sm:px-6">
          <ErrorBox
            error={errors[0]}
            retry={() => { void playback.refetch(); void readiness.refetch(); void reports.refetch() }}
          />
        </div>
      ) : null}
      <div className="grid lg:grid-cols-[minmax(0,0.9fr)_minmax(0,1.1fr)]">
        <div className="p-4 sm:p-6 lg:border-r lg:border-line" aria-busy={playback.isPending}>
          <div className="grid grid-cols-2 gap-3">
            <Metric
              label="I dag"
              loading={playback.isPending}
              value={summary ? formatNumber(summary.today) : "–"}
              unit={summary?.today === 1 ? "afspilning" : "afspilninger"}
            />
            <Metric
              label="Sidste 7 dage"
              loading={playback.isPending}
              value={summary ? formatNumber(summary.lastSevenDays) : "–"}
              unit={summary?.lastSevenDays === 1 ? "afspilning" : "afspilninger"}
            />
          </div>
          {summary ? (
            <div className="mt-4">
              <Sparkline days={summary.days} />
            </div>
          ) : null}
          <div className="mt-4 border-t border-line pt-3 text-sm">
            <div className="text-xs font-medium text-text-2">Senest set</div>
            {playback.isPending ? (
              <span aria-hidden className="mt-2 block h-4 w-40 animate-pulse rounded-[6px] bg-surface-2" />
            ) : summary?.latest ? (
              <div className="mt-1 flex flex-wrap items-baseline gap-x-1.5">
                <span className="font-medium">{summary.latest.viewer}</span>
                <span className="break-words text-text-2">{summary.latest.title}</span>
                <span className="text-xs text-text-3">· {formatRelative(summary.latest.at)}</span>
              </div>
            ) : <p className="mt-1 text-text-2">{summary ? "Ingen afspilninger endnu." : "Kan ikke vises lige nu."}</p>}
          </div>
        </div>
        <ul className="divide-y divide-line border-t border-line lg:border-t-0">
          <Row
            to="/klargoering"
            label="Klargøring"
            value={readinessValue}
            detail={readiness.error ? "Kunne ikke hente klargøringsstatus." : "Film på forsiden, der kan starte uden ventetid."}
          />
          <Row
            to="/fejlrapporter"
            label="Fejlrapporter"
            value={reportsValue}
            detail={reports.error
              ? "Kunne ikke hente fejlrapporter."
              : reports.isPending
                ? "Henter fejlrapporter…"
                : latestReport ? `Senest fra ${latestReport.viewer}: ${latestReport.title}` : "Personer kan rapportere et problem fra Min side."}
          />
          <Row
            to="/indstillinger/stremio"
            label="Afspilningsskjold"
            value={shield.label}
            detail={shield.detail}
          />
        </ul>
      </div>
    </Card>
  )
}
