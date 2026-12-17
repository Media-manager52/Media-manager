import { ChevronRight } from "lucide-react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import { cx, Skeleton } from "@/components/ui"

/** A KPI tile in the overview's top row: icon chip, label, big value and a quiet note. */
export function KpiTile({ to, label, value, detail, icon, tone = "neutral" }: {
  to?: string
  label: string
  value?: ReactNode
  detail?: ReactNode
  icon?: ReactNode
  tone?: "neutral" | "accent" | "bad" | "info"
}) {
  const chip = {
    neutral: "bg-surface-2 text-text-2",
    accent: "bg-accent-soft text-accent-strong",
    bad: "bg-bad-soft text-bad",
    info: "bg-info-soft text-info",
  }[tone]
  const body = (
    <>
      <span className="flex items-start justify-between gap-3">
        <span className="text-[13px] font-medium leading-snug text-text-2">{label}</span>
        {icon ? <span aria-hidden className={cx("flex size-8 shrink-0 items-center justify-center rounded-[10px]", chip)}>{icon}</span> : null}
      </span>
      <span className={cx("tabular mt-3 block text-[clamp(1.65rem,2.6vw,2.1rem)] font-semibold leading-none tracking-tight", tone === "bad" && "text-bad")}>
        {value === undefined ? <Skeleton className="inline-block h-7 w-14" /> : value}
      </span>
      {detail ? <span className="mt-2.5 block text-xs leading-relaxed text-text-3">{detail}</span> : null}
    </>
  )
  const classes = cx(
    "mm-kpi flex min-w-0 flex-col rounded-2xl border bg-surface p-4 shadow-card sm:p-5",
    tone === "bad" ? "border-bad/40" : "border-line",
    to && "transition-shadow hover:shadow-lift",
  )
  return to ? <Link to={to} className={classes}>{body}</Link> : <div className={classes}>{body}</div>
}

/** The quiet "see all" link in a card header, with a chevron and a full tap target. */
export function MoreLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link to={to} className="inline-flex min-h-10 shrink-0 items-center gap-1 rounded-lg text-sm font-medium text-accent-strong hover:underline">
      {children}
      <ChevronRight aria-hidden className="size-4" />
    </Link>
  )
}

/** A card heading with a soft icon in front of the text. */
export function CardTitle({ icon, children }: { icon?: ReactNode; children: ReactNode }) {
  return (
    <span className="inline-flex items-center gap-2">
      {icon ? <span aria-hidden className="text-text-3">{icon}</span> : null}
      {children}
    </span>
  )
}
