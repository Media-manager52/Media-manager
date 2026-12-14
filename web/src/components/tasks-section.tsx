import { useQuery } from "@tanstack/react-query"

import { loadSystemTasks } from "@/api/client"
import { Badge, Card, CardHeader, Empty, ErrorBox, ListSkeleton } from "@/components/ui"
import { formatDateTime, formatNumber, formatRelative } from "@/format"
import { taskName } from "@/lib/tasks"

/** System → Opgaver: the background work per kind, with what is waiting. */
export function TasksSection() {
  const tasks = useQuery({ queryKey: ["system-tasks"], queryFn: ({ signal }) => loadSystemTasks(signal), refetchInterval: 30_000 })
  if (tasks.error) return <ErrorBox error={tasks.error} retry={() => tasks.refetch()} />
  if (!tasks.data) return <Card><ListSkeleton rows={6} /></Card>
  const types = [...(tasks.data.event_types ?? [])].sort((a, b) => b.pending - a.pending || taskName(a.event_type).localeCompare(taskName(b.event_type), "da"))
  return (
    <Card>
      <CardHeader title="Opgaver" description="Baggrundsarbejdet pr. slags: hvad der venter, hvad der prøves igen, og hvornår det sidst skete. Opdateres hver halve minut." />
      {types.length === 0 ? <Empty title="Ingen opgaver endnu" /> : (
        <div className="overflow-x-auto" tabIndex={0} role="region" aria-label="Opgaver pr. slags">
          <table className="w-full text-left text-sm">
            <thead className="text-xs text-text-3">
              <tr className="border-b border-line"><th className="px-5 py-2 font-medium">Opgave</th><th className="px-3 font-medium">Venter</th><th className="px-3 font-medium">Prøves igen</th><th className="px-3 font-medium">Færdige</th><th className="px-5 font-medium">Senest</th></tr>
            </thead>
            <tbody>
              {types.map((type) => (
                <tr key={type.event_type} className="border-b border-line/60">
                  <td className="px-5 py-2"><span className="font-medium">{taskName(type.event_type)}</span><span className="block font-mono text-[11px] text-text-3">{type.event_type}</span></td>
                  <td className="px-3 tabular-nums">{type.pending ? <Badge tone={type.due ? "warn" : "info"}>{formatNumber(type.pending)}{type.due ? ` · ${formatNumber(type.due)} forfaldne` : ""}</Badge> : "0"}</td>
                  <td className="px-3 tabular-nums">{type.retrying ? <Badge tone="bad">{formatNumber(type.retrying)}</Badge> : "0"}</td>
                  <td className="px-3 tabular-nums">{formatNumber(type.completed)}</td>
                  <td className="px-5 text-text-2">{type.latest_at ? <span title={formatDateTime(type.latest_at)}>{formatRelative(type.latest_at)}</span> : "–"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  )
}
