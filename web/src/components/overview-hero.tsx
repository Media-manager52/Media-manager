import { useQuery } from "@tanstack/react-query"
import { Activity, AlertTriangle, CalendarClock, CheckCircle2, Film, Sparkles, Tv } from "lucide-react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import { loadCalendar, loadRecentAdditions, type APIDashboard, type APIRecentAddition } from "@/api/client"
import { sizedArtwork } from "@/components/poster"
import { KpiTile } from "@/components/overview-ui"
import { cx, Skeleton } from "@/components/ui"
import { formatNumber, formatRelative, formatWeekday } from "@/format"
import { describeVariant, titleHref } from "@/lib/links"
import { wideTiles, type Tile } from "@/lib/overview-tiles"

const episodeCode = (season: number, episode: number) => `S${String(season).padStart(2, "0")}E${String(episode).padStart(2, "0")}`

/**
 * The KPI tiles and picture tiles at the top of the overview: what needs the
 * owner, the library counts, the next episodes that air and the newest arrival.
 */
export function OverviewHero({ counts, paused }: { counts?: APIDashboard["counts"]; paused: boolean }) {
  const recent = useQuery({ queryKey: ["media", "recent"], queryFn: ({ signal }) => loadRecentAdditions(signal), refetchInterval: 60_000 })
  const calendar = useQuery({ queryKey: ["calendar"], queryFn: ({ signal }) => loadCalendar(signal) })
  const newest = recent.data?.[0]
  const tiles = wideTiles(
    calendar.data ?? [], recent.data ?? [], new Date(),
    (entry) => `${episodeCode(entry.season, entry.episode)}${entry.episode_title ? ` · ${entry.episode_title}` : ""} · ${formatWeekday(entry.air_date)}`,
    (item) => `${describeVariant(item)} · ${formatRelative(item.added_at)}`,
    titleHref,
  )
  const loading = recent.isPending || calendar.isPending
  const value = (count?: number) => (count === undefined ? undefined : formatNumber(count))
  return (
    <>
      <section aria-label="Tal for biblioteket" className="mm-kpi-row grid grid-cols-2 gap-4 xl:grid-cols-4">
        <KpiTile
          to="/handling"
          label="Kræver handling"
          icon={<AlertTriangle className="size-4" />}
          tone={counts?.needs_attention ? "bad" : "neutral"}
          value={value(counts?.needs_attention)}
          detail={counts ? (counts.needs_attention ? "Venter på en beslutning fra dig" : "Intet venter på dig") : undefined}
        />
        <KpiTile
          to="/arbejde"
          label="Åbne forløb"
          icon={<Activity className="size-4" />}
          tone="accent"
          value={value(counts?.active_workflows)}
          detail={paused ? "Baggrundsarbejde slået fra" : "Inkl. ventende forløb"}
        />
        <KpiTile to="/bibliotek?type=film" label="Film" icon={<Film className="size-4" />} tone="info" value={value(counts?.movies)} detail="I biblioteket" />
        <KpiTile to="/bibliotek?type=serier" label="Serier" icon={<Tv className="size-4" />} value={value(counts?.series)} detail="I biblioteket" />
      </section>
      <section aria-label="Lige nu" className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {loading ? (
          <>
            <Skeleton className="h-44 rounded-2xl sm:h-52 xl:h-56" />
            <Skeleton className="hidden h-52 rounded-2xl sm:block xl:h-56" />
            <Skeleton className="hidden h-56 rounded-2xl xl:block" />
          </>
        ) : (
          <>
            {tiles[0] ? <WideTile tile={tiles[0]} large className={cx(!tiles[1] && !newest && "sm:col-span-2 xl:col-span-3")} /> : <QuietTile className={cx(newest ? "xl:col-span-2" : "sm:col-span-2 xl:col-span-3")} />}
            {tiles[1] ? <WideTile tile={tiles[1]} /> : null}
            {newest ? <NewestTile item={newest} /> : null}
          </>
        )}
      </section>
    </>
  )
}

function Scrim() {
  return <div aria-hidden className="absolute inset-0 bg-gradient-to-t from-black/85 via-black/30 to-black/5" />
}

function Pill({ children }: { children: ReactNode }) {
  return <span className="absolute left-4 top-4 inline-flex items-center gap-1.5 rounded-full bg-black/55 px-2.5 py-1 text-[11px] font-medium text-white backdrop-blur">{children}</span>
}

function WideTile({ tile, large = false, className }: { tile: Tile; large?: boolean; className?: string }) {
  const image = sizedArtwork(tile.image, "w780")
  return (
    <Link to={tile.href} className={cx("group relative block h-44 overflow-hidden rounded-2xl border border-line bg-surface-3 shadow-card transition-shadow hover:shadow-lift sm:h-52 xl:h-56", className)}>
      {image ? <img src={image} alt="" loading="lazy" className="absolute inset-0 size-full object-cover transition-transform duration-500 group-hover:scale-[1.03]" /> : null}
      <Scrim />
      <Pill>{tile.label === "Næste afsnit" ? <CalendarClock aria-hidden className="size-3" /> : <Sparkles aria-hidden className="size-3" />}{tile.label}</Pill>
      <div className="absolute inset-x-5 bottom-4 text-white">
        <div className={cx("line-clamp-2 break-words font-semibold leading-snug tracking-tight", large ? "text-2xl" : "text-xl")}>{tile.title}</div>
        <div className="mt-0.5 line-clamp-2 break-words text-sm leading-snug text-white/85">{tile.detail}</div>
      </div>
    </Link>
  )
}

function NewestTile({ item }: { item: APIRecentAddition }) {
  const image = sizedArtwork(item.poster_url ?? item.backdrop_url, "w780")
  return (
    <Link to={titleHref(item.media_id)} className="group relative hidden h-56 overflow-hidden rounded-2xl border border-line bg-surface-3 shadow-card transition-shadow hover:shadow-lift xl:block">
      {image ? <img src={image} alt="" loading="lazy" className="absolute inset-0 size-full object-cover transition-transform duration-500 group-hover:scale-[1.03]" /> : null}
      <Scrim />
      <Pill><CheckCircle2 aria-hidden className="size-3" />Kom i biblioteket</Pill>
      <div className="absolute inset-x-5 bottom-4 text-white">
        <div className="line-clamp-2 text-xl font-semibold leading-tight tracking-tight">{item.title}</div>
        <div className="mt-0.5 truncate text-sm text-white/85">{describeVariant(item)} · {formatRelative(item.added_at)}</div>
      </div>
    </Link>
  )
}

/** Shown in place of the picture tiles while nothing airs and nothing has arrived yet. */
function QuietTile({ className }: { className?: string }) {
  return (
    <div className={cx("flex h-44 flex-col justify-end rounded-2xl border border-line bg-surface-2 p-5 sm:h-52 xl:h-56", className)}>
      <div className="text-lg font-semibold">Stille lige nu</div>
      <div className="mt-1 text-sm text-text-2">Ingen afsnit på vej i den kommende uge, og intet nyt er kommet i biblioteket endnu.</div>
    </div>
  )
}

