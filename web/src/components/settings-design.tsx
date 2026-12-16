import type { ReactNode } from "react"

import { Card, Switch, cx } from "@/components/ui"

/** A settings card in the approved design: title, quiet description and padded body. */
export function SettingsCard({ title, description, action, children, className, bodyClassName }: {
  title: ReactNode
  description?: ReactNode
  action?: ReactNode
  children: ReactNode
  className?: string
  bodyClassName?: string
}) {
  return (
    <Card className={cx("min-w-0", className)}>
      <div className="flex flex-wrap items-start justify-between gap-3 px-5 pt-5 sm:px-6">
        <div className="min-w-0 flex-1">
          <h2 className="flex flex-wrap items-center gap-2 text-base font-semibold tracking-tight">{title}</h2>
          {description ? <p className="mt-1 max-w-2xl text-sm leading-relaxed text-text-2">{description}</p> : null}
        </div>
        {action ? <div className="flex flex-wrap items-center gap-2">{action}</div> : null}
      </div>
      <div className={cx("px-5 pb-5 pt-4 sm:px-6 sm:pb-6", bodyClassName)}>{children}</div>
    </Card>
  )
}

export function HintBox({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cx("rounded-xl bg-surface-2 px-3.5 py-2.5 text-xs leading-relaxed text-text-2 [&_strong]:font-semibold [&_strong]:text-text", className)}>
      {children}
    </div>
  )
}

export function SwitchRow({ id, title, help, checked, onChange, disabled }: {
  id: string
  title: ReactNode
  help?: ReactNode
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
}) {
  return (
    <div className="flex items-start justify-between gap-4 py-1">
      <div className="min-w-0">
        <div id={id} className="text-sm font-semibold">{title}</div>
        {help ? <p id={`${id}-help`} className="mt-0.5 max-w-[66ch] text-sm leading-relaxed text-text-2">{help}</p> : null}
      </div>
      <Switch checked={checked} onChange={onChange} disabled={disabled} labelledBy={id} describedBy={help ? `${id}-help` : undefined} />
    </div>
  )
}

export const fieldLabelClass = "flex flex-col text-xs font-semibold text-text-2"
export const inlineFieldClass = "flex min-w-[130px] flex-1 flex-col text-xs font-semibold text-text-2"
