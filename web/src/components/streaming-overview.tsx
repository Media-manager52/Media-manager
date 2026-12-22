import { useQuery } from "@tanstack/react-query"
import { AlertTriangle, Stethoscope } from "lucide-react"

import { loadPlayback } from "@/api/client"
import { OwnerNotices } from "@/components/owner-notices"
import { MoreLink } from "@/components/overview-ui"
import { SetupBanner } from "@/components/setup-banner"
import { NowPlayingCard } from "@/features/playback/views"
import { StreamingSummaryCard } from "@/components/streaming-summary"
import { WhatsNewCard } from "@/components/whats-new"
import { Card, CardHeader, cx, ErrorBox, ListSkeleton, PageHeader } from "@/components/ui"
import { diagnose, formatPlayTime, topTitles } from "@/features/playback"
import { greeting } from "@/lib/overview-tiles"

/** The overview when only Nuvio/Stremio is used (Plex module hidden). */
export function StreamingOverview() {
  const playback = useQuery({ queryKey: ["playback", 7], queryFn: ({ signal }) => loadPlayback(7, signal), refetchInterval: 60_000 })

  const history = playback.data?.history
  const problems = history ? diagnose(history, Math.max(history.length, 1)).filter((entry) => entry.findings.some((finding) => finding.level === "bad")) : []
  const top = history ? topTitles(history, 5) : []
  const playbackUnavailable = playback.error && !playback.data

  return (
    <>
      <PageHeader className="mm-overview-header" title="Oversigt" eyebrow={greeting(new Date())} description="Hvad der sker i Nuvio og Stremio lige nu, og hvad der kræver dig." />
      <div className="flex flex-col gap-6">
        {playback.error ? <ErrorBox error={playback.error} retry={() => playback.refetch()} /> : null}
        <OwnerNotices />
        <SetupBanner />
        <NowPlayingCard />
        <StreamingSummaryCard />
        <WhatsNewCard />
        <div className="grid min-w-0 grid-cols-1 gap-6 xl:grid-cols-2">
          <Card className="min-w-0">
            <CardHeader title="Mest sete denne uge" description="Efter tid set. En serie tæller som én titel." action={<MoreLink to="/afspilning">Se alt</MoreLink>} />
            {playback.isPending ? <ListSkeleton rows={3} /> : playbackUnavailable ? (
              <p className="px-4 py-5 text-sm text-text-2 sm:px-6">Kan ikke vises lige nu.</p>
            ) : top.length === 0 ? <p className="px-4 py-5 text-sm text-text-2 sm:px-6">Ingen har set noget de sidste 7 dage.</p> : (
              <ol className="px-4 py-2 sm:px-6">
                {top.map((title, index) => (
                  <li key={title.key} className="flex items-center gap-3.5 border-t border-line py-3 first:border-t-0">
                    <span className={cx("w-6 shrink-0 text-center text-lg font-semibold tabular", index === 0 ? "text-accent-strong" : "text-text-3")}>{index + 1}</span>
                    {title.poster ? <img src={title.poster} alt="" loading="lazy" className="h-16 w-11 shrink-0 rounded-lg object-cover shadow-poster" /> : <span className="h-16 w-11 shrink-0 rounded-lg bg-surface-2" />}
                    <span className="min-w-0 flex-1">
                      <span className="line-clamp-2 break-words text-sm font-semibold">{title.title}</span>
                      <span className="mt-1 block text-xs text-text-3">{formatPlayTime(title.seconds) || "0 min"} · {title.people} {title.people === 1 ? "person" : "personer"}</span>
                    </span>
                  </li>
                ))}
              </ol>
            )}
          </Card>
          <Card className="min-w-0">
            <CardHeader title={<span className="flex items-center gap-2"><Stethoscope aria-hidden className="size-4 text-text-3" />Stream-tjek</span>} description="Afspilninger med problemer de sidste 7 dage." action={<MoreLink to="/afspilning">Se alle</MoreLink>} />
            {playback.isPending ? <ListSkeleton rows={3} /> : playbackUnavailable ? (
              <p className="px-4 py-5 text-sm text-text-2 sm:px-6">Kan ikke vises lige nu.</p>
            ) : problems.length === 0 ? (
              <p className="px-4 py-5 text-sm text-text-2 sm:px-6">Ingen problemer fundet i de gennemgåede afspilninger.</p>
            ) : (
              <ul className="divide-y divide-line">
                {problems.slice(0, 5).map(({ session, findings }) => (
                  <li key={session.id} className="flex items-start gap-3.5 px-4 py-3.5 text-sm sm:px-6">
                    <span aria-hidden className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-[10px] bg-bad-soft text-bad"><AlertTriangle className="size-4" /></span>
                    <span className="min-w-0 flex-1">
                      <span className="line-clamp-2 break-words font-medium">{session.title} <span className="font-normal text-text-3">· {session.viewer || "fælles link"}</span></span>
                      <p className="mt-0.5 break-words text-text-2"><span className="font-medium text-bad">Problem:</span> {findings.find((finding) => finding.level === "bad")?.title}</p>
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </Card>
        </div>
      </div>
    </>
  )
}
