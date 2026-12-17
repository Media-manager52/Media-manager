import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { loadBackgroundLanes, loadSystemTasks, setBackgroundLanePaused, type APIBackgroundLane } from "@/api/client"
import { useToast } from "@/components/toast"
import { Badge, Card, CardHeader, Empty, ErrorBox, ListSkeleton, Switch } from "@/components/ui"
import { formatDateTime, formatNumber, formatRelative } from "@/format"
import { backgroundLaneHelp, backgroundLaneName, backgroundLaneStatus, errorMessage } from "@/i18n"
import { taskName } from "@/lib/tasks"

export function BackgroundLanesCard() {
  const toast = useToast()
  const client = useQueryClient()
  const lanes = useQuery({ queryKey: ["system-lanes"], queryFn: ({ signal }) => loadBackgroundLanes(signal), refetchInterval: 30_000 })
  const update = useMutation({
    mutationFn: ({ id, paused }: { id: string; paused: boolean }) => setBackgroundLanePaused(id, paused),
    onSuccess: (saved) => {
      client.setQueryData<APIBackgroundLane[]>(["system-lanes"], (current) => current?.map((lane) => lane.id === saved.id ? saved : lane))
    },
    onError: (error) => toast("bad", errorMessage(error)),
  })
  return (
    <Card>
      <CardHeader title="Baggrundsbaner" description="Sæt de tunge baggrundsopgaver på pause med ét tryk. En kørsel, der er i gang, gør sin nuværende opgave færdig, før den holder pause. Når du slår den til igen, venter den på den næste planlagte tid." />
      {lanes.error ? <div className="px-5 pb-5"><ErrorBox error={lanes.error} retry={() => lanes.refetch()} /></div> : null}
      {!lanes.data && !lanes.error ? <ListSkeleton rows={4} /> : null}
      {lanes.data ? (
        <div className="px-5 pb-5">
          <ul className="status-list divide-y divide-line" aria-label="Baggrundsbaner">
            {lanes.data.map((lane) => (
              <li key={lane.id} className="flex items-start justify-between gap-4 py-3">
                <div>
                  <div id={`lane-${lane.id}`} className="text-sm font-medium">{backgroundLaneName(lane.id)}</div>
                  <p id={`lane-${lane.id}-help`} className="text-xs text-text-2">{backgroundLaneHelp(lane.id)}</p>
                  <p className="mt-1 text-xs font-medium text-text-2">{backgroundLaneStatus(lane)}</p>
                </div>
                {lane.pausable ? (
                  <Switch checked={!lane.paused} onChange={(running) => update.mutate({ id: lane.id, paused: !running })} disabled={update.isPending} labelledBy={`lane-${lane.id}`} describedBy={`lane-${lane.id}-help`} />
                ) : null}
              </li>
            ))}
          </ul>
          <p className="pt-3 text-xs text-text-3">Backup, beskeder og oprydning af databasen kan aldrig sættes på pause.</p>
        </div>
      ) : null}
    </Card>
  )
}

/** System → Opgaver: the background work per kind and the lanes the owner can pause. */
export function TasksSection() {
  return (
    <div className="flex flex-col gap-6">
      <BackgroundLanesCard />
      <TasksCard />
    </div>
  )
}

function TasksCard() {
  const tasks = useQuery({ queryKey: ["system-tasks"], queryFn: ({ signal }) => loadSystemTasks(signal), refetchInterval: 30_000 })
  if (tasks.error) return <ErrorBox error={tasks.error} retry={() => tasks.refetch()} />
  if (!tasks.data) return <Card><ListSkeleton rows={6} /></Card>
  const types = [...(tasks.data.event_types ?? [])].sort((a, b) => b.pending - a.pending || taskName(a.event_type).localeCompare(taskName(b.event_type), "da"))
  return (
    <Card>
      <CardHeader title="Opgaver" description="Baggrundsarbejdet pr. slags: hvad der venter, hvad der prøves igen, og hvornår det sidst skete. Opdateres hver halve minut." />
      {types.length === 0 ? <Empty title="Ingen opgaver endnu" /> : (
        <div className="overflow-x-auto" tabIndex={0} role="region" aria-label="Opgaver pr. slags">
          <table className="table w-full text-left text-sm sm:min-w-[36rem]">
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
