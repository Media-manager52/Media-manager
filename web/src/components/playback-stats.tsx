import { useState, type KeyboardEvent as ReactKeyboardEvent } from "react"
import { Stethoscope, TrendingUp } from "lucide-react"
import type { APIPlaybackSession } from "@/api/client"
import { dailyStats, diagnose, kidsScreenTime, qualityMix, sourceMix, topTitles, type DayStat, type ShareStat } from "@/lib/playback-stats"
import { formatPlayTime, viewerLabel } from "@/lib/playback"
import { Card, CardHeader, Segmented } from "@/components/ui"

type Metric = "plays" | "hours" | "start"

const metricInfo: Record<Metric, { label: string; value: (day: DayStat) => number | null; format: (value: number) => string; axis: (value: number) => string; empty: string }> = {
  plays: { label: "Afspilninger", value: (day) => day.plays, format: (v) => `${v} ${v === 1 ? "afspilning" : "afspilninger"}`, axis: (v) => v.toLocaleString("da-DK", { maximumFractionDigits: 1 }), empty: "Ingen afspilninger" },
  hours: { label: "Timer set", value: (day) => day.seconds / 3600, format: (v) => formatPlayTime(v * 3600) || "0 min", axis: (v) => formatPlayTime(v * 3600) || "0 min", empty: "Intet set" },
  start: { label: "Opstartstid", value: (day) => (day.startMs == null ? null : day.startMs / 1000), format: (v) => `${v.toLocaleString("da-DK", { maximumFractionDigits: 1 })} s (median)`, axis: (v) => `${v.toLocaleString("da-DK", { maximumFractionDigits: 1 })} s`, empty: "Ingen målinger" },
}

/** Daily bars for one measure; hover, tap or use the arrow keys for the exact value. */
function DailyChart({ days, metric }: { days: DayStat[]; metric: Metric }) {
  const info = metricInfo[metric]
  const [active, setActive] = useState<number | null>(null)
  const values = days.map(info.value)
  const max = Math.max(0, ...values.map((v) => v ?? 0))
  const height = 160
  const gap = 2
  const width = 720
  const barWidth = Math.max(2, width / days.length - gap)
  const step = barWidth + gap
  const labelEvery = Math.max(1, Math.ceil(days.length / 7))
  if (max === 0) {
    return <p className="px-5 py-10 text-center text-sm text-text-3">{info.empty} i perioden endnu.</p>
  }
  const onKeyDown = (event: ReactKeyboardEvent<SVGSVGElement>) => {
    if (event.key === "Escape") {
      setActive(null)
      return
    }
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return
    event.preventDefault()
    setActive((current) => {
      if (days.length === 0) return null
      if (current == null) return event.key === "ArrowLeft" ? days.length - 1 : 0
      return event.key === "ArrowLeft" ? Math.max(0, current - 1) : Math.min(days.length - 1, current + 1)
    })
  }
  const shown = active == null ? null : days[active]
  return (
    <div className="px-5 pb-4">
      <div className="relative">
        <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2">
          <div className="flex h-40 flex-col justify-between text-right text-[11px] leading-none text-text-3 tabular-nums" aria-hidden>
            <span>{info.axis(max)}</span>
            <span>{info.axis(max / 2)}</span>
            <span>0</span>
          </div>
          <svg
            viewBox={`0 0 ${days.length * step} ${height}`}
            className="h-40 w-full overflow-visible"
            role="img"
            aria-label={`${info.label} pr. dag`}
            tabIndex={0}
            preserveAspectRatio="none"
            onKeyDown={onKeyDown}
          >
            {[0.5, 1].map((f) => (
              <line key={f} x1={0} x2={days.length * step} y1={height - height * f} y2={height - height * f} className="stroke-line" strokeWidth={1} vectorEffect="non-scaling-stroke" strokeDasharray="3 4" />
            ))}
            <line x1={0} x2={days.length * step} y1={height} y2={height} className="stroke-line" strokeWidth={1} vectorEffect="non-scaling-stroke" />
            {days.map((day, index) => {
              const value = values[index] ?? 0
              const h = value > 0 ? Math.max(3, (value / max) * height) : 0
              return (
                <g key={day.day} onMouseEnter={() => setActive(index)} onMouseLeave={() => setActive(null)} onClick={() => setActive(index)}>
                  <rect x={index * step} y={0} width={step} height={height} fill="transparent" />
                  {h > 0 ? (
                    <rect x={index * step + gap / 2} y={height - h} width={barWidth} height={h} rx={Math.min(4, barWidth / 2)} className={active === index ? "fill-text" : "fill-accent"} />
                  ) : null}
                </g>
              )
            })}
          </svg>
          <span aria-hidden />
          <div className="mt-1 flex justify-between text-[11px] text-text-3" aria-hidden>
            {days.map((day, index) => (index % labelEvery === 0 || index === days.length - 1 ? <span key={day.day}>{day.label}</span> : null))}
          </div>
        </div>
        {shown ? (
          <div className="pointer-events-none absolute right-0 top-0 rounded-lg border border-line bg-surface px-3 py-2 text-xs shadow-card" role="status">
            <div className="font-semibold text-text">{shown.label}</div>
            <div className="text-text-2">{values[active!] == null ? info.empty : info.format(values[active!] ?? 0)}</div>
            <div className="text-text-3">{shown.people} {shown.people === 1 ? "person" : "personer"}{shown.slowStarts ? ` · ${shown.slowStarts} langsomme starter` : ""}</div>
          </div>
        ) : null}
      </div>
      <details className="mt-3 text-sm">
        <summary className="min-h-10 cursor-pointer py-2.5 text-text-2 hover:text-text">Vis som tabel</summary>
        <div className="mt-2 overflow-x-auto" tabIndex={0} role="region" aria-label="Afspilninger pr. dag">
          <table className="w-full min-w-[30rem] text-left text-xs">
            <thead className="text-[11px] uppercase tracking-wide text-text-3"><tr><th className="py-1 font-medium">Dag</th><th className="font-medium">Afspilninger</th><th className="font-medium">Set</th><th className="font-medium">Personer</th><th className="font-medium">Opstart (median)</th></tr></thead>
            <tbody>
              {days.filter((day) => day.plays > 0).reverse().map((day) => (
                <tr key={day.day} className="border-t border-line">
                  <td className="py-1">{day.label}</td><td>{day.plays}</td><td>{formatPlayTime(day.seconds) || "0 min"}</td><td>{day.people}</td><td>{day.startMs == null ? "–" : `${(day.startMs / 1000).toLocaleString("da-DK", { maximumFractionDigits: 1 })} s`}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  )
}

/** Share of watch time as labelled horizontal bars (one hue: it is magnitude). */
function ShareBars({ title, items }: { title: string; items: ShareStat[] }) {
  const total = items.reduce((sum, item) => sum + item.seconds, 0)
  return (
    <Card>
      <CardHeader title={title} description="Andel af tiden set i perioden" />
      <ul className="space-y-3 px-5 pb-5">
        {items.slice(0, 6).map((item) => {
          const percent = total > 0 ? Math.round((item.seconds / total) * 100) : 0
          return (
            <li key={item.name} className="text-sm">
              <div className="mb-1 flex justify-between gap-3"><span className="font-medium">{item.name}</span><span className="text-text-2">{percent} % · {item.plays} {item.plays === 1 ? "afspilning" : "afspilninger"}</span></div>
              <div className="h-2 rounded-full bg-surface-2"><div className="h-2 rounded-full bg-accent" style={{ width: `${Math.max(percent, item.seconds > 0 ? 2 : 0)}%` }} /></div>
            </li>
          )
        })}
      </ul>
    </Card>
  )
}

export function PlaybackStats({ history, days, windowLabel }: { history: APIPlaybackSession[]; days: number; windowLabel: string }) {
  const [metric, setMetric] = useState<Metric>("plays")
  if (history.length === 0) return null
  const daily = dailyStats(history, Math.max(days, 1))
  const top = topTitles(history, 8)
  const problems = diagnose(history, 12)
  const screenTime = days >= 7 ? kidsScreenTime(history, 7) : null
  const hasScreenTime = (screenTime?.children.length ?? 0) > 0
  return (
    <div className="space-y-6">
      {days > 1 ? (
        <Card>
          <CardHeader
            title={<span className="flex items-center gap-2"><TrendingUp aria-hidden className="size-4 text-accent-strong" />Udvikling</span>}
            description={`Pr. dag, de sidste ${windowLabel}. Hold musen over en dag, eller tryk på den, for tallene.`}
            action={<Segmented label="Vis" value={metric} onChange={setMetric} options={[{ value: "plays", label: "Afspilninger" }, { value: "hours", label: "Timer set" }, { value: "start", label: "Opstartstid" }]} />}
          />
          {/* A new measure starts with no day selected. */}
          <DailyChart key={metric} days={daily} metric={metric} />
        </Card>
      ) : null}
      {hasScreenTime && screenTime ? (
        <div className="grid gap-4 lg:grid-cols-2">
          <ScreenTimeCard screenTime={screenTime} />
          <div className="grid gap-4">
            <ShareBars title="Kilder" items={sourceMix(history)} />
            <ShareBars title="Kvalitet" items={qualityMix(history)} />
          </div>
        </div>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          <ShareBars title="Kilder" items={sourceMix(history)} />
          <ShareBars title="Kvalitet" items={qualityMix(history)} />
        </div>
      )}
      <Card>
        <CardHeader title="Mest sete" description={`Efter tid set de sidste ${windowLabel}. En serie tæller som én titel.`} />
        <ol className="grid gap-3 px-5 pb-5 sm:grid-cols-2 xl:grid-cols-4">
          {top.map((title, index) => (
            <li key={title.key} className="flex min-w-0 items-center gap-3">
              <span className="w-5 shrink-0 text-right font-serif text-lg font-semibold leading-none text-text-3">{index + 1}</span>
              {title.poster ? <img src={title.poster} alt="" loading="lazy" className="h-16 w-11 shrink-0 rounded-md object-cover shadow-poster" /> : <span className="h-16 w-11 shrink-0 rounded-md bg-surface-2" />}
              <span className="min-w-0">
                <span className="block truncate font-medium">{title.title}</span>
                <span className="block truncate text-xs text-text-2">{[title.year ? String(title.year) : "", formatPlayTime(title.seconds) || "0 min", `${title.people} ${title.people === 1 ? "person" : "personer"}`].filter(Boolean).join(" · ")}</span>
              </span>
            </li>
          ))}
        </ol>
      </Card>
      <Card>
        <CardHeader
          title={<span className="flex items-center gap-2"><Stethoscope aria-hidden className="size-4 text-accent-strong" />Stream-tjek</span>}
          description="Afspilninger, der ikke gik godt, med forklaring og et forslag. Bygger på det, serveren så: opstartstid, hastighed og hvor langt personen nåede."
        />
        {problems.length === 0 ? (
          <p className="px-5 pb-5 text-sm text-text-2">Ingen problemer fundet i perioden.</p>
        ) : (
          <ul className="divide-y divide-line">
            {problems.map(({ session, findings }) => (
              <li key={session.id} className="px-5 py-3">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <span className="font-medium">{session.title}{session.season ? ` · S${session.season}E${session.episode ?? 0}` : ""}</span>
                  <span className="text-xs text-text-3">{viewerLabel(session)} · {new Date(session.started_at).toLocaleString("da-DK", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" })}</span>
                </div>
                {findings.map((finding) => (
                  <p key={finding.title} className="mt-1 text-sm">
                    <span className={finding.level === "bad" ? "font-medium text-bad" : "font-medium text-warn"}>{finding.level === "bad" ? "Problem" : "Bemærk"}: {finding.title}.</span>{" "}
                    <span className="text-text-2">{finding.advice}</span>
                  </p>
                ))}
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  )
}

/** Skærmtid: each child's watch time per day for the last week. */
function ScreenTimeCard({ screenTime }: { screenTime: ReturnType<typeof kidsScreenTime> }) {
  const { labels, children } = screenTime
  if (children.length === 0) return null
  const minutes = (seconds: number) => (seconds < 60 ? (seconds > 0 ? "< 1 min" : "–") : formatPlayTime(seconds))
  return (
    <Card className="min-w-0">
      <CardHeader title="Skærmtid" description="Hvor længe børnene (Unge og Børn) har set noget hver dag den sidste uge. Tæller den dag, de startede." />
      <p className="px-5 pt-2 text-xs text-text-3 sm:hidden">Træk til siden for at se alle dage.</p>
      <div className="overflow-x-auto px-5 pb-5" tabIndex={0} role="region" aria-label="Skærmtid pr. barn">
        <table className="w-full min-w-[36rem] text-left text-sm">
          <thead className="text-[11px] uppercase tracking-wide text-text-3">
            <tr><th className="py-1.5 font-medium">Barn</th>{labels.map((label) => <th key={label} className="py-1.5 font-medium">{label}</th>)}<th className="py-1.5 font-medium">I alt</th></tr>
          </thead>
          <tbody>
            {children.map((child) => (
              <tr key={child.name} className="border-t border-line">
                <td className="py-1.5 font-medium">{child.name}</td>
                {child.days.map((seconds, i) => <td key={labels[i]} className="py-1.5 tabular-nums text-text-2">{minutes(seconds)}</td>)}
                <td className="py-1.5 font-medium tabular-nums">{minutes(child.total)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  )
}
