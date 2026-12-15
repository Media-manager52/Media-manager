import { useQuery } from "@tanstack/react-query"

import { loadWeeklySummary } from "@/api/client"
import { Card, CardHeader, ErrorBox, Skeleton } from "@/components/ui"
import { formatNumber } from "@/format"
import { kindLabel, playbackFailureLabel } from "@/i18n"

function formatHours(seconds: number): string {
  const hours = seconds / 3600
  return `${hours.toLocaleString("da-DK", { maximumFractionDigits: 1 })} t`
}

function Stat({ label, value, detail }: { label: string; value: string; detail?: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-text-2">{label}</dt>
      <dd className="text-lg font-semibold">{value}</dd>
      {detail ? <dd className="truncate text-xs text-text-2">{detail}</dd> : null}
    </div>
  )
}

/** Last week's plays, watch time, top titles and problem reports, read from the server. */
export function WeeklySummaryCard() {
  const query = useQuery({ queryKey: ["overview", "weekly-summary"], queryFn: ({ signal }) => loadWeeklySummary(signal), refetchInterval: 300_000 })
  const summary = query.data
  const failureDetail = summary && summary.failures > 0 && summary.top_failure_reason
    ? `${formatNumber(summary.top_failure_count ?? 0)} × ${playbackFailureLabel(summary.top_failure_reason)}`
    : undefined
  const reportDetail = summary && summary.problem_reports > 0 ? `${formatNumber(summary.self_healed)} klaret automatisk` : undefined
  return (
    <Card className="mt-6">
      <section aria-label="Den seneste uge">
        <CardHeader title="Den seneste uge" description="Afspilninger og fejl de sidste syv dage." />
        {query.error ? <div className="p-4"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
        {query.isPending ? <div className="grid gap-3 p-5 sm:grid-cols-2 lg:grid-cols-4">{Array.from({ length: 4 }, (_, index) => <Skeleton key={index} className="h-16" />)}</div> : null}
        {summary ? (
          <div className="grid gap-5 p-5 lg:grid-cols-[1.4fr_1fr]">
            <dl className="grid grid-cols-2 gap-4 sm:grid-cols-4">
              <Stat label="Afspilninger" value={formatNumber(summary.plays)} />
              <Stat label="Timer set" value={formatHours(summary.watched_seconds)} />
              <Stat label="Fejlede afspilninger" value={formatNumber(summary.failures)} detail={failureDetail} />
              <Stat label="Fejlrapporter" value={formatNumber(summary.problem_reports)} detail={reportDetail} />
            </dl>
            <div className="min-w-0">
              <h3 className="text-xs font-medium text-text-2">Mest sete titler</h3>
              {summary.top_titles.length === 0 ? (
                <p className="mt-1.5 text-sm text-text-2">Ingen afspilninger den seneste uge.</p>
              ) : (
                <ol aria-label="Mest sete titler" className="mt-1.5 space-y-1.5 text-sm">
                  {summary.top_titles.map((title, index) => (
                    <li key={`${title.kind ?? ""}-${title.title}`} className="flex items-center justify-between gap-3">
                      <span className="min-w-0 truncate">
                        <span className="mr-2 text-text-3">{index + 1}.</span>
                        {title.title}
                        {title.kind ? <span className="text-text-3"> · {kindLabel(title.kind)}</span> : null}
                      </span>
                      <span className="shrink-0 text-text-2">{formatNumber(title.plays)}</span>
                    </li>
                  ))}
                </ol>
              )}
            </div>
          </div>
        ) : null}
      </section>
    </Card>
  )
}
