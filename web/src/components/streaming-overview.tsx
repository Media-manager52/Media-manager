import { useQuery } from "@tanstack/react-query"
import { Activity, Gauge, MessageSquareWarning, Stethoscope, Users } from "lucide-react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import { loadPlayback, loadReadiness, loadSupportTickets } from "@/api/client"
import { NowPlayingCard } from "@/components/playback"
import { WhatsNewCard } from "@/components/whats-new"
import { Card, CardHeader, ErrorBox, PageHeader, Skeleton } from "@/components/ui"
import { formatPlayTime } from "@/lib/playback"
import { diagnose, topTitles } from "@/lib/playback-stats"
import { greeting } from "@/lib/overview-tiles"

function Tile({ to, label, value, detail, icon }: { to: string; label: string; value: string; detail: string; icon: ReactNode }) {
  return (
    <Link to={to} className="rounded-2xl border border-line bg-surface p-4 shadow-card transition-colors hover:bg-surface-2">
      <div className="flex items-center justify-between text-sm text-text-2"><span>{label}</span><span aria-hidden className="text-accent-strong">{icon}</span></div>
      <div className="mt-1 text-2xl font-semibold tabular-nums">{value}</div>
      <div className="mt-0.5 text-xs text-text-3">{detail}</div>
    </Link>
  )
}

const startOfToday = () => {
  const now = new Date()
  return new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
}

/** The overview when only Nuvio/Stremio is used (Plex module hidden). */
export function StreamingOverview() {
  const playback = useQuery({ queryKey: ["playback", 7], queryFn: ({ signal }) => loadPlayback(7, signal), refetchInterval: 60_000 })
  const readiness = useQuery({ queryKey: ["readiness"], queryFn: ({ signal }) => loadReadiness(signal), refetchInterval: 300_000 })
  const reports = useQuery({ queryKey: ["support", "open"], queryFn: ({ signal }) => loadSupportTickets("open", signal), refetchInterval: 60_000 })

  const history = playback.data?.history ?? []
  const today = history.filter((session) => Date.parse(session.started_at) >= startOfToday())
  const weekSeconds = history.reduce((sum, session) => sum + Math.max(0, (Date.parse(session.ended_at ?? session.last_activity) - Date.parse(session.started_at)) / 1000), 0)
  const people = new Set(history.map((session) => session.viewer_id || session.viewer || "fælles")).size
  const firstScreen = (readiness.data ?? []).reduce((sum, profile) => ({ films: sum.films + (profile.premeasure?.first_screen.films ?? 0), covered: sum.covered + (profile.premeasure?.first_screen.covered ?? 0) }), { films: 0, covered: 0 })
  const ready = firstScreen.films ? Math.round((firstScreen.covered / firstScreen.films) * 100) : null
  const problems = diagnose(history, 50).filter((entry) => entry.findings.some((finding) => finding.level === "bad"))
  const top = topTitles(history, 5)

  return (
    <>
      <PageHeader title="Oversigt" eyebrow={greeting(new Date())} description="Hvad der sker i Nuvio og Stremio lige nu, og hvad der kræver dig." />
      {playback.error ? <ErrorBox error={playback.error} retry={() => playback.refetch()} /> : null}
      <WhatsNewCard />
      <NowPlayingCard />
      <div className="mt-6 grid grid-cols-2 gap-3.5 lg:grid-cols-4">
        {playback.isPending ? Array.from({ length: 4 }, (_, i) => <Skeleton key={i} className="h-28 rounded-2xl" />) : (
          <>
            <Tile to="/afspilning" label="I dag" value={String(today.length)} detail={today.length === 1 ? "afspilning" : "afspilninger"} icon={<Activity className="size-4" />} />
            <Tile to="/afspilning" label="Sidste 7 dage" value={formatPlayTime(weekSeconds) || "0 min"} detail={`${history.length} afspilninger · ${people} ${people === 1 ? "person" : "personer"}`} icon={<Users className="size-4" />} />
            <Tile to="/klargoering" label="Klar på forsiden" value={ready == null ? "–" : `${ready} %`} detail={ready == null ? "Ingen nattekørsel endnu" : `${firstScreen.covered} af ${firstScreen.films} film starter med det samme`} icon={<Gauge className="size-4" />} />
            <Tile to="/fejlrapporter" label="Fejlrapporter" value={String(reports.data?.length ?? 0)} detail={(reports.data?.length ?? 0) === 0 ? "Ingen åbne" : "åbne – svar personerne"} icon={<MessageSquareWarning className="size-4" />} />
          </>
        )}
      </div>
      <div className="mt-6 grid gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader title="Mest sete denne uge" description="Efter tid set. En serie tæller som én titel." action={<Link to="/afspilning" className="text-sm font-medium text-accent-strong hover:underline">Se alt</Link>} />
          {top.length === 0 ? <p className="px-5 pb-5 text-sm text-text-2">Ingen har set noget de sidste 7 dage.</p> : (
            <ol className="space-y-3 px-5 pb-5">
              {top.map((title, index) => (
                <li key={title.key} className="flex items-center gap-3">
                  <span className="w-4 text-right text-sm font-semibold text-text-3">{index + 1}</span>
                  {title.poster ? <img src={title.poster} alt="" loading="lazy" className="h-14 w-10 rounded-md object-cover shadow-poster" /> : <span className="h-14 w-10 rounded-md bg-surface-2" />}
                  <span className="min-w-0"><span className="block truncate font-medium">{title.title}</span><span className="text-xs text-text-2">{formatPlayTime(title.seconds) || "0 min"} · {title.people} {title.people === 1 ? "person" : "personer"}</span></span>
                </li>
              ))}
            </ol>
          )}
        </Card>
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><Stethoscope aria-hidden className="size-4 text-accent-strong" />Stream Doctor</span>} description="Afspilninger med problemer de sidste 7 dage." action={<Link to="/afspilning" className="text-sm font-medium text-accent-strong hover:underline">Se alle</Link>} />
          {problems.length === 0 ? <p className="px-5 pb-5 text-sm text-text-2">Ingen problemer fundet.</p> : (
            <ul className="divide-y divide-line">
              {problems.slice(0, 5).map(({ session, findings }) => (
                <li key={session.id} className="px-5 py-2.5 text-sm">
                  <span className="font-medium">{session.title}</span> <span className="text-text-3">· {session.viewer || "fælles link"}</span>
                  <p className="text-text-2"><span className="font-medium text-bad">Problem:</span> {findings.find((finding) => finding.level === "bad")?.title}</p>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </>
  )
}
