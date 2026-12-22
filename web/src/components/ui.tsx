import { AlertTriangle, Loader2, Search, X } from "lucide-react"
import { useEffect, useId, useRef, type ButtonHTMLAttributes, type KeyboardEvent, type ReactNode } from "react"
import { Link, NavLink } from "react-router"

import { useChosenTab } from "@/lib/chosen-tab"
import type { Tone } from "@/lib/tone"
import { errorMessage } from "@/i18n"

export function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(" ")
}

const toneClasses: Record<Tone, string> = {
  good: "bg-good-soft text-good",
  warn: "bg-warn-soft text-warn",
  bad: "bg-bad-soft text-bad",
  info: "bg-accent-soft text-accent-strong",
  neutral: "bg-surface-2 text-text-2",
}

export function Badge({ tone = "neutral", children, className }: { tone?: Tone; children: ReactNode; className?: string }) {
  return (
    <span className={cx("inline-flex h-[22px] max-w-full items-center gap-1 truncate rounded-full px-2 text-[11.5px] font-semibold", toneClasses[tone], className)}>
      {children}
    </span>
  )
}

export function Dot({ tone }: { tone: Tone }) {
  const color = { good: "bg-good", warn: "bg-warn", bad: "bg-bad", info: "bg-accent", neutral: "bg-text-3" }[tone]
  return <span aria-hidden className={cx("inline-block size-[7px] shrink-0 rounded-full", color)} />
}

type ButtonVariant = "primary" | "secondary" | "secondary-danger" | "ghost" | "ghost-danger" | "danger" | "inverse"
const buttonClasses: Record<ButtonVariant, string> = {
  primary: "bg-text text-surface hover:opacity-90",
  secondary: "border border-line bg-surface text-text hover:bg-surface-2",
  "secondary-danger": "border border-line bg-surface text-bad hover:bg-bad-soft",
  ghost: "bg-transparent text-text-2 hover:bg-surface-2 hover:text-text",
  "ghost-danger": "bg-transparent text-bad hover:bg-bad-soft",
  danger: "bg-bad-soft text-bad hover:brightness-95",
  inverse: "bg-text text-bg hover:opacity-90",
}

export function Button({ variant = "secondary", busy, children, className, disabled, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: ButtonVariant; busy?: boolean }) {
  return (
    <button
      type="button"
      {...rest}
      aria-busy={busy || undefined}
      disabled={disabled || busy}
      className={cx(
        "mm-button inline-flex min-h-10 min-w-10 items-center justify-center gap-2 rounded-[10px] px-3.5 text-[13px] font-semibold transition-colors disabled:cursor-not-allowed disabled:opacity-50",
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
  return <Tag className={cx("rounded-[16px] border border-line bg-surface shadow-card", className)}>{children}</Tag>
}

export function CardHeader({ title, description, action }: { title: ReactNode; description?: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-4 px-[22px] pt-[18px] last:pb-[18px]">
      <div className="min-w-0 flex-1 basis-[220px]">
        <h2 className="mm-card-title text-[15px] font-semibold tracking-[-0.01em]">{title}</h2>
        {description ? <p className="mt-[3px] text-[12.5px] text-text-2">{description}</p> : null}
      </div>
      {action}
    </div>
  )
}

export function PageHeader({ title, description, actions, eyebrow, className }: { title: string; description?: ReactNode; actions?: ReactNode; eyebrow?: ReactNode; className?: string }) {
  useEffect(() => {
    document.title = `${title} · Media Manager`
  }, [title])
  return (
    <header className={cx("mm-page-header mb-[26px] flex flex-wrap items-end justify-between gap-6", className)}>
      <div className="min-w-0">
        {eyebrow ? <div className="mb-2.5 text-[11px] font-semibold uppercase tracking-[0.15em] text-text-3">{eyebrow}</div> : null}
        <h1 className="[font-family:var(--serif)] text-[clamp(34px,4.2vw,46px)] font-normal leading-[1.02] tracking-[-0.012em]">{title}</h1>
        {description ? <p className="mt-[9px] max-w-2xl text-[14.5px] leading-[1.55] text-text-2">{description}</p> : null}
      </div>
      {actions ? <div className="flex w-full flex-wrap gap-2.5 sm:w-auto">{actions}</div> : null}
    </header>
  )
}

export function Stat({ label, value, tone, to, hint }: { label: string; value: ReactNode; tone?: Tone; to?: string; hint?: ReactNode }) {
  const body = (
    <>
      <div className="flex items-center gap-2 text-[12.5px] font-medium text-text-2">
        {tone ? <Dot tone={tone} /> : null}
        {label}
      </div>
      <div className="tabular mt-3 text-[clamp(26px,2.6vw,34px)] font-semibold leading-none tracking-[-0.035em]">{value}</div>
      {hint ? <div className="mt-2 text-xs text-text-3">{hint}</div> : null}
    </>
  )
  const classes = "block rounded-[16px] border border-line bg-surface px-5 pt-[18px] pb-4 shadow-card"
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
  return <div aria-hidden className={cx("animate-pulse rounded-[10px] bg-surface-2", className)} />
}

export function ListSkeleton({ rows = 4 }: { rows?: number }) {
  return (
    <div className="space-y-3 px-[22px] py-4">
      {Array.from({ length: rows }, (_, index) => <Skeleton key={index} className="h-10" />)}
    </div>
  )
}

export function ErrorBox({ error, retry }: { error: unknown; retry?: () => void }) {
  const message = errorMessage(error)
  const unauthorized = typeof error === "object" && error !== null && "status" in error && (error as { status: number }).status === 401
  return (
    <div role="alert" className="flex flex-wrap items-start gap-3 rounded-[12px] border border-bad/25 bg-bad-soft p-4 text-[13px] text-bad">
      <AlertTriangle aria-hidden className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 flex-1">
        <div className="font-semibold">{unauthorized ? "Du er ikke logget ind" : "Kunne ikke hente data"}</div>
        <div className="mt-0.5 break-words">{unauthorized ? "Log ind igen via Cosmos, og genindlæs siden." : message}</div>
      </div>
      {retry ? <Button variant="ghost-danger" className="hover:bg-surface!" onClick={retry}>Prøv igen</Button> : null}
    </div>
  )
}

/** The end of a long list: shows the next batch, and nothing once all are shown. */
export function ShowMore({ remaining, onClick }: { remaining: number; onClick: () => void }) {
  if (remaining <= 0) return null
  return <div className="flex justify-center border-t border-line px-[22px] py-4"><Button onClick={onClick}>Vis flere ({remaining.toLocaleString("da-DK")} tilbage)</Button></div>
}

export function Empty({ title, children, icon }: { title: string; children?: ReactNode; icon?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-1.5 px-5 py-[34px] text-center text-text-2">
      {icon ? <div className="mb-1 grid size-[42px] place-items-center rounded-[13px] bg-surface-2 text-text-3">{icon}</div> : null}
      <div className="font-semibold text-text">{title}</div>
      {children ? <div className="max-w-[36ch] text-[12.5px]">{children}</div> : null}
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
        className={cx("min-h-10 w-full rounded-[10px] border border-line bg-surface pl-9 text-[13px] placeholder:text-text-3", value ? "pr-11" : "pr-3")}
      />
      {value ? (
        <button
          type="button"
          aria-label="Ryd søgning"
          onClick={() => { onChange(""); inputRef.current?.focus() }}
          className="absolute right-0 top-1/2 flex size-10 -translate-y-1/2 items-center justify-center rounded-[10px] text-text-3 hover:bg-surface-2 hover:text-text"
        >
          <X aria-hidden className="size-3.5" />
        </button>
      ) : null}
    </div>
  )
}

export function Segmented<T extends string>({ value, options, onChange, label }: { value: T; options: Array<{ value: T; label: string; count?: number }>; onChange: (value: T) => void; label: string }) {
  const refs = useRef<Array<HTMLButtonElement | null>>([])
  const selected = options.findIndex((option) => option.value === value)
  const choose = (index: number) => {
    const option = options[index]
    if (!option) return
    onChange(option.value)
    refs.current[index]?.focus()
  }
  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>, index: number) => {
    let next = index
    switch (event.key) {
      case "ArrowRight":
      case "ArrowDown":
        next = (index + 1) % options.length
        break
      case "ArrowLeft":
      case "ArrowUp":
        next = (index - 1 + options.length) % options.length
        break
      case "Home":
        next = 0
        break
      case "End":
        next = options.length - 1
        break
      default:
        return
    }
    event.preventDefault()
    choose(next)
  }
  return (
    <div role="radiogroup" aria-label={label} className="flex max-w-full gap-0.5 overflow-x-auto rounded-[10px] border border-line bg-surface-2 p-[3px]">
      {options.map((option, index) => {
        const checked = value === option.value
        return (
          <button
            key={option.value}
            ref={(node) => { refs.current[index] = node }}
            type="button"
            role="radio"
            aria-checked={checked}
            tabIndex={checked || (selected < 0 && index === 0) ? 0 : -1}
            onKeyDown={(event) => onKeyDown(event, index)}
            onClick={() => onChange(option.value)}
            className={cx(
              "flex min-h-10 shrink-0 items-center gap-1.5 rounded-[7px] px-[11px] text-[12.5px] font-medium transition-colors",
              checked ? "bg-surface font-semibold text-text shadow-card" : "text-text-2 hover:text-text",
            )}
          >
            {option.label}
            {option.count !== undefined ? <span className="tabular text-[11px] text-text-3">{option.count}</span> : null}
          </button>
        )
      })}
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
      className="inline-flex h-10 w-12 shrink-0 items-center justify-center rounded-[10px] disabled:cursor-not-allowed disabled:opacity-50"
    >
      <span aria-hidden className={cx("relative block h-[25px] w-[42px] rounded-full border transition-colors", checked ? "border-accent bg-accent" : "border-line bg-surface-3")}>
        <span className={cx("absolute left-[2px] top-[2px] size-[19px] rounded-full bg-white shadow-[0_1px_3px_rgba(14,21,37,0.25)] transition-transform", checked ? "translate-x-[17px]" : "translate-x-0")} />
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
      className="m-auto w-[min(32rem,calc(100vw-2rem))] rounded-[18px] border border-line bg-surface p-0 text-text shadow-lift backdrop:bg-black/50 backdrop:backdrop-blur-[5px]"
    >
      <div className="flex items-start justify-between gap-3.5 px-[22px] pt-5">
        <h2 id={titleId} className="[font-family:var(--serif)] text-[27px] font-normal leading-[1.08] tracking-[-0.01em]">{title}</h2>
        <button type="button" onClick={onClose} aria-label="Luk" className="inline-flex size-10 shrink-0 items-center justify-center rounded-[10px] text-text-3 hover:bg-surface-2 hover:text-text">
          <X className="size-4" />
        </button>
      </div>
      <div className="px-[22px] pt-3.5 pb-5 text-[13.5px] leading-[1.55] text-text-2">{children}</div>
      {footer ? <div className="flex flex-wrap justify-end gap-2 border-t border-line bg-surface-2/40 px-[22px] py-3.5">{footer}</div> : null}
    </dialog>
  )
}

export function KeyValue({ items }: { items: Array<[string, ReactNode]> }) {
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-[18px] gap-y-[9px] text-[13px]">
      {items.map(([key, value]) => (
        <div key={key} className="contents">
          <dt className="text-text-3">{key}</dt>
          <dd className="min-w-0 break-words font-medium">{value}</dd>
        </div>
      ))}
    </dl>
  )
}

export function Progress({ value, max, tone = "info", label }: { value: number; max: number; tone?: Tone; label: string }) {
  const percent = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0
  const color = { good: "bg-good", warn: "bg-warn", bad: "bg-bad", info: "bg-accent", neutral: "bg-text-3" }[tone]
  return (
    <div role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={max} aria-valuenow={value} className="h-[6px] w-full overflow-hidden rounded-full bg-surface-2">
      <div className={cx("h-full rounded-full transition-[width] duration-[400ms]", color)} style={{ width: `${percent}%` }} />
    </div>
  )
}

/** Section links shown as underline tabs; the current page is highlighted. */
export function PillNav({ label, items }: { label: string; items: Array<{ to: string; label: string; end?: boolean }> }) {
  const row = useChosenTab(items.length)
  return (
    <nav ref={row} aria-label={label} className="mb-6 flex max-w-full gap-[22px] self-start overflow-x-auto border-b border-line">
      {items.map((entry) => (
        <NavLink
          key={entry.to}
          end={entry.end}
          to={entry.to}
          className={({ isActive }) => cx(
            "relative inline-flex min-h-10 min-w-10 shrink-0 items-center justify-center whitespace-nowrap pb-3 text-[13.5px] transition-colors",
            isActive
              ? "font-semibold text-text after:absolute after:inset-x-0 after:-bottom-px after:h-0.5 after:rounded-[2px] after:bg-text"
              : "font-medium text-text-2 hover:text-text",
          )}
        >
          {entry.label}
        </NavLink>
      ))}
    </nav>
  )
}
