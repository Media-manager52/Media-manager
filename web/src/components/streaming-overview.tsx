import { useQuery } from "@tanstack/react-query"
import { Stethoscope } from "lucide-react"
import { Link } from "react-router"

import { loadPlayback } from "@/api/client"
import { OwnerNotices } from "@/components/owner-notices"
import { NowPlayingCard } from "@/components/playback"
import { StreamingSummaryCard } from "@/components/streaming-summary"
import { WhatsNewCard } from "@/components/whats-new"
import { Card, CardHeader, ErrorBox, PageHeader } from "@/components/ui"
import { formatPlayTime } from "@/lib/playback"
import { diagnose, topTitles } from "@/lib/playback-stats"
import { greeting } from "@/lib/overview-tiles"

/** The overview when only Nuvio/Stremio is used (Plex module hidden). */
export function StreamingOverview() {
  const playback = useQuery({ queryKey: ["playback", 7], queryFn: ({ signal }) => loadPlayback(7, signal), refetchInterval: 60_000 })

  const history = playback.data?.history ?? []
  const problems = diagnose(history, 50).filter((entry) => entry.findings.some((finding) => finding.level === "bad"))
  const top = topTitles(history, 5)

  return (
    <>
      <PageHeader title="Oversigt" eyebrow={greeting(new Date())} description="Hvad der sker i Nuvio og Stremio lige nu, og hvad der kræver dig." />
      {playback.error ? <ErrorBox error={playback.error} retry={() => playback.refetch()} /> : null}
      <OwnerNotices />
      <WhatsNewCard />
      <NowPlayingCard />
      <StreamingSummaryCard />
      <div className="mt-6 grid gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader title="Mest sete denne uge" description="Efter tid set. En serie tæller som én titel." action={<Link to="/afspilning" className="inline-flex min-h-10 min-w-10 items-center justify-center text-sm font-medium text-accent-strong hover:underline">Se alt</Link>} />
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
          <CardHeader title={<span className="flex items-center gap-2"><Stethoscope aria-hidden className="size-4 text-accent-strong" />Stream Doctor</span>} description="Afspilninger med problemer de sidste 7 dage." action={<Link to="/afspilning" className="inline-flex min-h-10 min-w-10 items-center justify-center text-sm font-medium text-accent-strong hover:underline">Se alle</Link>} />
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
