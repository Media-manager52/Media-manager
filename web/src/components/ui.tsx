import { AlertTriangle, Loader2, Search, X } from "lucide-react"
import { useEffect, useId, useRef, type ButtonHTMLAttributes, type ReactNode } from "react"
import { Link, NavLink } from "react-router"

import type { Tone } from "@/lib/tone"
import { errorMessage } from "@/i18n"

export function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(" ")
}

const toneClasses: Record<Tone, string> = {
  good: "bg-good-soft text-good",
  warn: "bg-warn-soft text-warn",
  bad: "bg-bad-soft text-bad",
  info: "bg-info-soft text-info",
  neutral: "bg-surface-3 text-text-2",
}

export function Badge({ tone = "neutral", children, className }: { tone?: Tone; children: ReactNode; className?: string }) {
  return (
    <span className={cx("inline-flex max-w-full items-center gap-1 truncate rounded-full px-2 py-0.5 text-xs font-medium", toneClasses[tone], className)}>
      {children}
    </span>
  )
}

export function Dot({ tone }: { tone: Tone }) {
  const color = { good: "bg-good", warn: "bg-warn", bad: "bg-bad", info: "bg-info", neutral: "bg-text-3" }[tone]
  return <span aria-hidden className={cx("inline-block size-2 shrink-0 rounded-full", color)} />
}

type ButtonVariant = "primary" | "secondary" | "ghost" | "danger" | "inverse"
const buttonClasses: Record<ButtonVariant, string> = {
  primary: "bg-text text-bg hover:opacity-90 shadow-sm",
  secondary: "bg-surface border border-line text-text hover:bg-surface-2",
  ghost: "text-text-2 hover:bg-surface-2 hover:text-text",
  danger: "bg-bad-soft text-bad hover:brightness-95",
  inverse: "bg-text text-bg hover:opacity-90 shadow-sm",
}

export function Button({ variant = "secondary", busy, children, className, disabled, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: ButtonVariant; busy?: boolean }) {
  return (
    <button
      type="button"
      {...rest}
      disabled={disabled || busy}
      className={cx(
        "inline-flex min-h-10 min-w-10 items-center justify-center gap-2 rounded-lg px-3.5 text-sm font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50",
        buttonClasses[variant],
        className,
      )}
    >
      {busy ? <Loader2 aria-hidden className="size-4 animate-spin" /> : null}
      {children}
    </button>
  )
}

export function Card({ children, className, as: Tag = "section" }: { children: ReactNode; className?: string; as?: "section" | "div" | "article" | "li" }) {
  return <Tag className={cx("rounded-2xl border border-line bg-surface shadow-card", className)}>{children}</Tag>
}

export function CardHeader({ title, description, action }: { title: ReactNode; description?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3 border-b border-line px-5 py-4">
      <div className="min-w-0">
        <h2 className="text-base font-semibold">{title}</h2>
        {description ? <p className="mt-0.5 text-sm text-text-2">{description}</p> : null}
      </div>
      {action}
    </div>
  )
}

export function PageHeader({ title, description, actions, eyebrow }: { title: string; description?: ReactNode; actions?: ReactNode; eyebrow?: ReactNode }) {
  useEffect(() => {
    document.title = `${title} · Media Manager`
  }, [title])
  return (
    <header className="mb-6 flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        {eyebrow ? <div className="mb-1 text-sm text-text-3">{eyebrow}</div> : null}
        <h1 className="text-2xl font-semibold tracking-tight sm:text-3xl">{title}</h1>
        {description ? <p className="mt-1 max-w-2xl text-text-2">{description}</p> : null}
      </div>
      {actions ? <div className="flex w-full flex-wrap gap-2 sm:w-auto">{actions}</div> : null}
    </header>
  )
}

export function Stat({ label, value, tone, to, hint }: { label: string; value: ReactNode; tone?: Tone; to?: string; hint?: ReactNode }) {
  const body = (
    <>
      <div className="flex items-center gap-2 text-sm text-text-2">
        {tone ? <Dot tone={tone} /> : null}
        {label}
      </div>
      <div className="tabular mt-2 text-3xl font-semibold tracking-tight">{value}</div>
      {hint ? <div className="mt-1 text-xs text-text-3">{hint}</div> : null}
    </>
  )
  const classes = "block rounded-2xl border border-line bg-surface p-4 shadow-card"
  return to ? <Link to={to} className={cx(classes, "transition-colors hover:border-text-3")}>{body}</Link> : <div className={classes}>{body}</div>
}

export function Spinner({ label = "Henter…" }: { label?: string }) {
  return (
    <div role="status" className="flex items-center gap-2 py-10 text-sm text-text-2">
      <Loader2 aria-hidden className="size-4 animate-spin" />
      {label}
    </div>
  )
}

export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cx("animate-pulse rounded-lg bg-surface-3", className)} />
}

export function ListSkeleton({ rows = 4 }: { rows?: number }) {
  return (
    <div className="space-y-3 px-5 py-4">
      {Array.from({ length: rows }, (_, index) => <Skeleton key={index} className="h-10" />)}
    </div>
  )
}

export function ErrorBox({ error, retry }: { error: unknown; retry?: () => void }) {
  const message = errorMessage(error)
  const unauthorized = typeof error === "object" && error !== null && "status" in error && (error as { status: number }).status === 401
  return (
    <div role="alert" className="flex flex-wrap items-start gap-3 rounded-xl border border-bad/30 bg-bad-soft p-4 text-sm text-bad">
      <AlertTriangle aria-hidden className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 flex-1">
        <div className="font-medium">{unauthorized ? "Du er ikke logget ind" : "Kunne ikke hente data"}</div>
        <div className="mt-0.5 break-words opacity-90">{unauthorized ? "Log ind igen via Cosmos, og genindlæs siden." : message}</div>
      </div>
      {retry ? <Button variant="ghost" onClick={retry} className="text-bad">Prøv igen</Button> : null}
    </div>
  )
}

/** The end of a long list: shows the next batch, and nothing once all are shown. */
export function ShowMore({ remaining, onClick }: { remaining: number; onClick: () => void }) {
  if (remaining <= 0) return null
  return <div className="flex justify-center border-t border-line p-4"><Button onClick={onClick}>Vis flere ({remaining.toLocaleString("da-DK")} tilbage)</Button></div>
}

export function Empty({ title, children, icon }: { title: string; children?: ReactNode; icon?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 px-6 py-14 text-center">
      {icon ? <div className="text-text-3">{icon}</div> : null}
      <div className="font-medium">{title}</div>
      {children ? <div className="max-w-md text-sm text-text-2">{children}</div> : null}
    </div>
  )
}

export function SearchField({ value, onChange, placeholder, label, maxLength }: { value: string; onChange: (value: string) => void; placeholder: string; label: string; maxLength?: number }) {
  const id = useId()
  const inputRef = useRef<HTMLInputElement>(null)
  return (
    <div className="relative w-full sm:w-72 sm:flex-none">
      <label htmlFor={id} className="sr-only">{label}</label>
      <Search aria-hidden className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-text-3" />
      <input
        ref={inputRef}
        id={id}
        type="search"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        maxLength={maxLength}
        placeholder={placeholder}
        className={cx("min-h-10 w-full rounded-lg border border-line bg-surface pl-9 text-sm placeholder:text-text-3", value ? "pr-11" : "pr-3")}
      />
      {value ? (
        <button
          type="button"
          aria-label="Ryd søgning"
          onClick={() => { onChange(""); inputRef.current?.focus() }}
          className="absolute right-0 top-1/2 flex size-10 -translate-y-1/2 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text"
        >
          <X aria-hidden className="size-3.5" />
        </button>
      ) : null}
    </div>
  )
}

export function Segmented<T extends string>({ value, options, onChange, label }: { value: T; options: Array<{ value: T; label: string; count?: number }>; onChange: (value: T) => void; label: string }) {
  return (
    <div role="radiogroup" aria-label={label} className="flex max-w-full gap-1 overflow-x-auto rounded-xl bg-surface-2 p-1">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          role="radio"
          aria-checked={value === option.value}
          onClick={() => onChange(option.value)}
          className={cx(
            "flex min-h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-sm font-medium transition-colors",
            value === option.value ? "bg-surface text-text shadow-sm" : "text-text-2 hover:text-text",
          )}
        >
          {option.label}
          {option.count !== undefined ? <span className="tabular text-xs text-text-3">{option.count}</span> : null}
        </button>
      ))}
    </div>
  )
}

/** An on/off switch with a 48x40 hit area around the smaller visual track. */
export function Switch({ checked, onChange, disabled, labelledBy, describedBy }: {
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  labelledBy: string
  describedBy?: string
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-labelledby={labelledBy}
      aria-describedby={describedBy}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className="inline-flex h-10 w-12 shrink-0 items-center justify-center rounded-lg disabled:cursor-not-allowed disabled:opacity-50"
    >
      <span aria-hidden className={cx("relative block h-7 w-12 rounded-full border border-line transition-colors", checked ? "bg-accent" : "bg-surface-2")}>
        <span className={cx("absolute top-0.5 size-5.5 rounded-full bg-white shadow transition-all", checked ? "left-[1.4rem]" : "left-0.5")} />
      </span>
    </button>
  )
}

/** Accessible modal built on <dialog>, used for confirmations. */
export function Dialog({ open, onClose, title, children, footer }: { open: boolean; onClose: () => void; title: string; children: ReactNode; footer?: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  useEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    if (open && !dialog.open) dialog.showModal()
    if (!open && dialog.open) dialog.close()
  }, [open])
  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onClose={onClose}
      onCancel={(event) => { event.preventDefault(); onClose() }}
      className="m-auto w-[min(32rem,calc(100vw-2rem))] rounded-2xl border border-line bg-surface p-0 text-text shadow-card backdrop:bg-black/50"
    >
      <div className="flex items-start justify-between gap-3 border-b border-line px-5 py-4">
        <h2 id={titleId} className="text-base font-semibold">{title}</h2>
        <button type="button" onClick={onClose} aria-label="Luk" className="inline-flex size-10 shrink-0 items-center justify-center rounded-lg text-text-3 hover:text-text">
          <X className="size-4" />
        </button>
      </div>
      <div className="px-5 py-4 text-sm text-text-2">{children}</div>
      {footer ? <div className="flex flex-wrap justify-end gap-2 border-t border-line px-5 py-3">{footer}</div> : null}
    </dialog>
  )
}

export function KeyValue({ items }: { items: Array<[string, ReactNode]> }) {
  return (
    <dl className="grid grid-cols-[minmax(7rem,auto)_1fr] gap-x-4 gap-y-2 text-sm">
      {items.map(([key, value]) => (
        <div key={key} className="contents">
          <dt className="text-text-3">{key}</dt>
          <dd className="min-w-0 break-words">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

export function Progress({ value, max, tone = "info", label }: { value: number; max: number; tone?: Tone; label: string }) {
  const percent = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0
  const color = { good: "bg-good", warn: "bg-warn", bad: "bg-bad", info: "bg-info", neutral: "bg-text-3" }[tone]
  return (
    <div role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={max} aria-valuenow={value} className="h-1.5 w-full overflow-hidden rounded-full bg-surface-3">
      <div className={cx("h-full rounded-full", color)} style={{ width: `${percent}%` }} />
    </div>
  )
}

/** Section links shown as pills, like the segmented filters; the current page is highlighted. */
export function PillNav({ label, items }: { label: string; items: Array<{ to: string; label: string; end?: boolean }> }) {
  return (
    <nav aria-label={label} className="mb-6 flex max-w-full gap-1 self-start overflow-x-auto rounded-xl bg-surface-2 p-1 sm:w-fit">
      {items.map((entry) => (
        <NavLink key={entry.to} end={entry.end} to={entry.to} className={({ isActive }) => cx("flex min-h-10 shrink-0 items-center rounded-lg px-3 text-sm font-medium transition-colors", isActive ? "bg-surface text-text shadow-sm" : "text-text-2 hover:text-text")}>
          {entry.label}
        </NavLink>
      ))}
    </nav>
  )
}

