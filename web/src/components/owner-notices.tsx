import { useQuery } from "@tanstack/react-query"
import { ChevronRight } from "lucide-react"
import { Link } from "react-router"

import { loadNotices } from "@/api/client"
import { Card, CardHeader, Dot } from "@/components/ui"

/** Owner notices at the top of Oversigt: plain Danish with what to do. */
export function OwnerNotices() {
  const query = useQuery({ queryKey: ["notices"], queryFn: ({ signal }) => loadNotices(signal), refetchInterval: 60_000 })
  const notices = query.data?.notices ?? []
  if (query.error || notices.length === 0) return null
  return (
    <Card className="mb-6">
      <CardHeader title="Værd at vide" description="Ting i systemet, der kræver din opmærksomhed." />
      <ul className="divide-y divide-line">
        {notices.map((notice) => (
          <li key={`${notice.code}-${notice.detail}`} className="flex items-start gap-3 px-5 py-3 text-sm">
            <span className="mt-1.5"><Dot tone={notice.level === "error" ? "bad" : "warn"} /></span>
            <div className="min-w-0 flex-1">
              <div className="font-medium">{notice.title}</div>
              <div className="text-text-2">{notice.detail}</div>
            </div>
            {notice.href ? (
              <Link to={notice.href} className="inline-flex shrink-0 items-center gap-1 font-medium text-accent-strong hover:underline">
                Se mere<ChevronRight aria-hidden className="size-4" />
              </Link>
            ) : null}
          </li>
        ))}
      </ul>
    </Card>
  )
}
