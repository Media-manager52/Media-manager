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
    <div className="min-w-0 rounded-xl border border-line bg-surface-2/50 p-3 sm:p-4">
      <dt className="break-words text-xs font-medium leading-snug text-text-2">{label}</dt>
      <dd className="tabular mt-2 break-words text-2xl font-semibold leading-none tracking-tight">{value}</dd>
      {detail ? <dd className="mt-2 break-words text-xs leading-relaxed text-text-3">{detail}</dd> : null}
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
    <Card>
      <section aria-label="Den seneste uge">
        <CardHeader title="Den seneste uge" description="Afspilninger og fejl de sidste syv dage." />
        {query.error ? <div className="p-5"><ErrorBox error={query.error} retry={() => query.refetch()} /></div> : null}
        {query.isPending ? <div className="grid gap-3 p-6 sm:grid-cols-2 lg:grid-cols-4">{Array.from({ length: 4 }, (_, index) => <Skeleton key={index} className="h-24 rounded-xl" />)}</div> : null}
        {summary ? (
          <div className="grid gap-6 p-6 lg:grid-cols-[1.4fr_1fr]">
            <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <Stat label="Afspilninger" value={formatNumber(summary.plays)} />
              <Stat label="Timer set" value={formatHours(summary.watched_seconds)} />
              <Stat label="Fejlede afspilninger" value={formatNumber(summary.failures)} detail={failureDetail} />
              <Stat label="Fejlrapporter" value={formatNumber(summary.problem_reports)} detail={reportDetail} />
            </dl>
            <div className="min-w-0">
              <h3 className="text-xs font-medium text-text-2">Mest sete titler</h3>
              {summary.top_titles.length === 0 ? (
                <p className="mt-2 text-sm text-text-2">Ingen afspilninger den seneste uge.</p>
              ) : (
                <ol aria-label="Mest sete titler" className="mt-1 text-sm">
                  {summary.top_titles.map((title, index) => (
                    <li key={`${title.kind ?? ""}-${title.title}`} className="flex items-center justify-between gap-3 border-t border-line py-2.5 first:border-t-0">
                      <span className="min-w-0 break-words">
                        <span className="mr-2 text-xs font-semibold tabular text-text-3">{index + 1}.</span>
                        {title.title}
                        {title.kind ? <span className="text-text-3"> · {kindLabel(title.kind)}</span> : null}
                      </span>
                      <span className="shrink-0 text-xs font-semibold tabular text-text-2">{formatNumber(title.plays)}</span>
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
