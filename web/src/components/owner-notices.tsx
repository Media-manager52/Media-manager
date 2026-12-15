import { useQuery } from "@tanstack/react-query"
import { AlertTriangle, ChevronRight, X } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import { loadNotices, type APINotice } from "@/api/client"
import { Card, CardHeader, cx } from "@/components/ui"

const dismissedPrefix = "mm-notice-dismissed:"

function today(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`
}

function dismissed(notice: APINotice): boolean {
  try {
    return localStorage.getItem(dismissedPrefix + notice.code) === today()
  } catch {
    return false
  }
}

/** Owner notices at the top of Oversigt: plain Danish with what to do. */
export function OwnerNotices() {
  const [, setRevision] = useState(0)
  const query = useQuery({ queryKey: ["notices"], queryFn: ({ signal }) => loadNotices(signal), refetchInterval: 60_000 })
  const notices = (query.data?.notices ?? []).filter((notice) => !dismissed(notice))
  if (query.error || notices.length === 0) return null
  const dismiss = (notice: APINotice) => {
    try {
      localStorage.setItem(dismissedPrefix + notice.code, today())
    } catch {
      // Private mode: the notice just shows again next time.
    }
    setRevision((value) => value + 1)
  }
  return (
    <Card>
      <CardHeader title="Værd at vide" description="Ting i systemet, der kræver din opmærksomhed." />
      <ul className="divide-y divide-line">
        {notices.map((notice) => (
          <li key={`${notice.code}-${notice.detail}`} className="flex items-start gap-3.5 px-6 py-4 text-sm">
            <span aria-hidden className={cx("mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-[10px]", notice.level === "error" ? "bg-bad-soft text-bad" : "bg-warn-soft text-warn")}>
              <AlertTriangle className="size-4" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="font-semibold">{notice.title}</div>
              <div className="mt-0.5 text-text-2">{notice.detail}</div>
            </div>
            {notice.href ? (
              <Link to={notice.href} className="inline-flex min-h-10 shrink-0 items-center gap-1 font-medium text-accent-strong hover:underline">
                Se mere<ChevronRight aria-hidden className="size-4" />
              </Link>
            ) : null}
            <button type="button" onClick={() => dismiss(notice)} aria-label={`Skjul ${notice.title}`} title="Skjul" className="inline-flex size-10 shrink-0 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text"><X aria-hidden className="size-4" /></button>
          </li>
        ))}
      </ul>
    </Card>
  )
}
