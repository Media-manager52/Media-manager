import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { useDeferredValue, useRef, useState } from "react"

import { loadHost, loadSystemLogs, type APIHost } from "@/api/client"
import { Card, CardHeader, cx, ErrorBox, ListSkeleton, SearchField, Segmented } from "@/components/ui"
import { formatBytes } from "@/format"

function Meter({ label, used, total, detail }: { label: string; used: number; total: number; detail: string }) {
  const percent = total > 0 ? Math.round((used / total) * 100) : 0
  return (
    <div className="rounded-xl border border-line bg-surface-2/50 p-4">
      <div className="text-sm text-text-2">{label}</div>
      <div className="mt-1 text-2xl font-semibold tabular-nums">{percent} %</div>
      <div className="mt-2 h-2 rounded-full bg-surface-2" role="progressbar" aria-label={label} aria-valuenow={percent} aria-valuemin={0} aria-valuemax={100}>
        <div className={cx("h-2 rounded-full", percent >= 90 ? "bg-bad" : percent >= 75 ? "bg-warn" : "bg-accent")} style={{ width: `${percent}%` }} />
      </div>
      <div className="mt-1.5 text-xs text-text-3">{detail}</div>
    </div>
  )
}

const mbit = (bytes: number, seconds: number) => (seconds > 0 ? ((bytes * 8) / seconds / 1e6).toLocaleString("da-DK", { maximumFractionDigits: 1 }) : "–")

/** System → Server: CPU, memory, disks and this service's network traffic. */
export function HostSection() {
  const previous = useRef<APIHost | null>(null)
  const [rate, setRate] = useState<{ rx: string; tx: string } | null>(null)
  const host = useQuery({
    queryKey: ["host"],
    queryFn: async ({ signal }) => {
      const next = await loadHost(signal)
      const before = previous.current
      if (before) {
        const seconds = (Date.parse(next.at) - Date.parse(before.at)) / 1000
        setRate({ rx: mbit(next.net_rx_bytes - before.net_rx_bytes, seconds), tx: mbit(next.net_tx_bytes - before.net_tx_bytes, seconds) })
      }
      previous.current = next
      return next
    },
    refetchInterval: 5000,
  })
  if (host.error) return <ErrorBox error={host.error} retry={() => host.refetch()} />
  if (!host.data) return <Card><ListSkeleton rows={3} /></Card>
  const data = host.data
  const memUsed = data.mem_total_bytes - data.mem_available_bytes
  return (
    <div className="space-y-5">
      <Card>
        <CardHeader title="Server" description={`Opdateres hvert 5. sekund · ${data.cpus} CPU-kerner · oppe i ${Math.floor(data.uptime_hours / 24)} dage`} />
        <div className="grid gap-3 px-5 pb-5 sm:grid-cols-2 xl:grid-cols-4">
          <Meter label="CPU" used={data.cpu_percent ?? 0} total={100} detail={`Belastning ${data.load1.toLocaleString("da-DK")} (5 min: ${data.load5.toLocaleString("da-DK")})`} />
          <Meter label="Hukommelse" used={memUsed} total={data.mem_total_bytes} detail={`${formatBytes(memUsed)} af ${formatBytes(data.mem_total_bytes)}`} />
          <div className="rounded-xl border border-line bg-surface-2/50 p-4">
            <div className="text-sm text-text-2">Netværk (Media Manager)</div>
            <div className="mt-1 text-2xl font-semibold tabular-nums">{rate ? `${rate.tx} Mbit/s` : "…"}</div>
            <div className="mt-1.5 text-xs text-text-3">ud til seerne · ind: {rate ? `${rate.rx} Mbit/s` : "…"}</div>
          </div>
          {data.disks.map((disk) => (
            <Meter key={disk.path} label={disk.label} used={disk.total_bytes - disk.free_bytes} total={disk.total_bytes} detail={`${disk.free_bytes > 0 ? formatBytes(disk.free_bytes) : "0 B"} ledig af ${formatBytes(disk.total_bytes)}`} />
          ))}
        </div>
      </Card>
    </div>
  )
}

const levelTone: Record<string, string> = { ERROR: "text-bad", WARN: "text-warn", INFO: "text-text-3", DEBUG: "text-text-3" }

/** System → Log: the newest log lines, secrets hidden. */
export function LogSection() {
  const [level, setLevel] = useState("INFO")
  const [input, setInput] = useState("")
  const q = useDeferredValue(input.trim())
  const logs = useQuery({ queryKey: ["logs", level, q], queryFn: ({ signal }) => loadSystemLogs(level, q, signal), refetchInterval: 5000, placeholderData: keepPreviousData })
  return (
    <Card>
      <CardHeader title="Log" description="De nyeste linjer fra serveren, nyeste først. Nøgler, adgangskoder og personlige adresser er skjult. Opdateres hvert 5. sekund." />
      <div className="flex flex-wrap items-center gap-3 px-5 pb-3">
        <Segmented label="Niveau" value={level} onChange={setLevel} options={[{ value: "INFO", label: "Alt" }, { value: "WARN", label: "Advarsler" }, { value: "ERROR", label: "Fejl" }]} />
        <div className="min-w-48 flex-1"><SearchField value={input} onChange={setInput} label="Søg i loggen" placeholder="Søg i loggen" /></div>
      </div>
      {logs.error ? <div className="px-5 pb-5"><ErrorBox error={logs.error} retry={() => logs.refetch()} /></div> : null}
      <ol className="max-h-[60vh] overflow-y-auto border-t border-line font-mono text-xs" aria-label="Loglinjer">
        {(logs.data ?? []).map((entry, index) => (
          <li key={`${entry.time}-${index}`} className="flex gap-3 border-b border-line/60 px-5 py-1.5 transition-colors hover:bg-surface-2/60">
            <time className="shrink-0 text-text-3" dateTime={entry.time}>{new Date(entry.time).toLocaleTimeString("da-DK")}</time>
            <span className={cx("w-12 shrink-0 font-semibold", levelTone[entry.level])}>{entry.level}</span>
            <span className="min-w-0 break-words">{entry.message}</span>
          </li>
        ))}
        {logs.data && logs.data.length === 0 ? <li className="px-5 py-4 font-sans text-sm text-text-2">Ingen linjer.</li> : null}
      </ol>
    </Card>
  )
}
