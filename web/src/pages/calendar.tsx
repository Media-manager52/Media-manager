import { useMutation, useQuery } from "@tanstack/react-query"
import { CalendarDays } from "lucide-react"
import { useState } from "react"
import { Link } from "react-router"

import { loadCalendar, premeasureTonight, type APICalendarEntry } from "@/api/client"
import { CardGridSkeleton } from "@/components/media-card"
import { sizedArtwork } from "@/components/poster"
import { Badge, Button, Card, Dot, Empty, ErrorBox, PageHeader, SearchField, Segmented } from "@/components/ui"
import { formatWeekday, pluralize } from "@/format"
import { errorMessage, premeasureTonightResultText, stateLabel, stateTone } from "@/i18n"
import { groupCalendarDay, type CalendarGroup } from "@/lib/calendar-groups"
import { titleHref } from "@/lib/links"

function localDay(value: string | undefined): string {
  return (value ?? "").slice(0, 10)
}

const copenhagenDateFormat = new Intl.DateTimeFormat("en-GB", { timeZone: "Europe/Copenhagen", year: "numeric", month: "2-digit", day: "2-digit" })

/** Today's date in Europe/Copenhagen as YYYY-MM-DD. */
export function copenhagenDay(now = new Date()): string {
  const parts = copenhagenDateFormat.formatToParts(now)
  const part = (type: string) => parts.find((entry) => entry.type === type)?.value ?? ""
  return `${part("year")}-${part("month")}-${part("day")}`
}

type CalendarView = "alle" | "kommer" | "seneste"

export function CalendarPage() {
  const query = useQuery({ queryKey: ["calendar"], queryFn: ({ signal }) => loadCalendar(signal) })
  const [view, setView] = useState<CalendarView>("alle")
  const [search, setSearch] = useState("")
  const tonight = useMutation({ mutationFn: () => premeasureTonight() })
  const todayKey = copenhagenDay()
  const yesterdayKey = shiftDay(todayKey, -1)
  const tomorrowKey = shiftDay(todayKey, 1)
  const minDay = shiftDay(todayKey, -7)
  const inWindow = [...(query.data ?? [])]
    .filter((entry) => localDay(entry.air_date) >= minDay)
    .sort((a, b) => a.air_date.localeCompare(b.air_date))
  const upcomingCount = inWindow.filter((entry) => localDay(entry.air_date) >= todayKey).length
  const recentCount = inWindow.filter((entry) => localDay(entry.air_date) < todayKey).length
  const needle = search.trim().toLocaleLowerCase("da")
  const groups = new Map<string, APICalendarEntry[]>()
  for (const entry of inWindow) {
    const key = localDay(entry.air_date)
    if (view === "kommer" && key < todayKey) continue
    if (view === "seneste" && key >= todayKey) continue
    if (needle && !entry.media_title.toLocaleLowerCase("da").includes(needle) && !(entry.episode_title ?? "").toLocaleLowerCase("da").includes(needle)) continue
    groups.set(key, [...(groups.get(key) ?? []), entry])
  }
  const hasFilters = view !== "alle" || needle.length > 0
  const hasTonight = (query.data ?? []).some((entry) => localDay(entry.air_date) === todayKey)
  const noTonight = !query.isPending && !query.error && !hasTonight
  return (
    <>
      <PageHeader
        title="Kalender"
        description="Afsnit fra den seneste uge og dem, der kommer. Media Manager søger automatisk, når de er sendt."
        actions={
          <>
            {inWindow.length > 0 ? <SearchField value={search} onChange={setSearch} placeholder="Søg i serier" label="Søg i kalenderen" /> : null}
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="primary" busy={tonight.isPending} disabled={!hasTonight || query.isPending} aria-describedby={noTonight ? "tonight-empty" : undefined} onClick={() => tonight.mutate()}>
                Klargør til i aften
              </Button>
              {noTonight ? <span id="tonight-empty" className="text-sm text-text-3">Der er ingen afsnit i aften.</span> : null}
              {tonight.isPending ? <span role="status" className="text-sm text-text-2">Klargør til i aften …</span> : null}
              {tonight.data ? <span role="status" className="text-sm text-text-2">{premeasureTonightResultText(tonight.data)}</span> : null}
              {tonight.error ? <span role="alert" className="text-sm text-bad">{errorMessage(tonight.error)}</span> : null}
            </div>
          </>
        }
      />
      {inWindow.length > 0 ? (
        <div className="mb-5 flex flex-wrap items-center gap-3">
          <Segmented
            label="Vis afsnit"
            value={view}
            onChange={setView}
            options={[
              { value: "alle", label: "Alle", count: inWindow.length },
              { value: "kommer", label: "Kommer", count: upcomingCount },
              { value: "seneste", label: "Seneste uge", count: recentCount },
            ]}
          />
        </div>
      ) : null}
      {query.error ? <ErrorBox error={query.error} retry={() => query.refetch()} /> : null}
      {query.isPending ? <CardGridSkeleton /> : null}
      {!query.isPending && inWindow.length === 0 && !query.error ? (
        <Card><Empty title="Ingen afsnit i kalenderen" icon={<CalendarDays className="size-8" />}>Når du følger serier med kommende eller nylige afsnit, vises de her.</Empty></Card>
      ) : null}
      {!query.isPending && inWindow.length > 0 && groups.size === 0 && !query.error ? (
        <Card>
          <Empty title="Ingen afsnit passer til filteret" icon={<CalendarDays className="size-8" />}>
            <p>Prøv et andet søgeord eller vis alle dage.</p>
            {hasFilters ? <div className="mt-3"><Button onClick={() => { setView("alle"); setSearch("") }}>Vis alle</Button></div> : null}
          </Empty>
        </Card>
      ) : null}
      <div className="flex flex-col gap-9">
        {[...groups.entries()].map(([day, entries]) => (
          <section key={day} aria-label={formatWeekday(`${day}T12:00:00`)}>
            <div className="mb-3 flex items-center gap-2">
              <h2 className={day === todayKey ? "text-lg font-semibold tracking-tight text-accent-strong first-letter:uppercase" : day < todayKey ? "text-lg font-semibold tracking-tight text-text-2 first-letter:uppercase" : "text-lg font-semibold tracking-tight first-letter:uppercase"}>{formatWeekday(`${day}T12:00:00`)}</h2>
              {day === todayKey ? <Badge tone="info">I dag</Badge> : day === tomorrowKey ? <Badge>I morgen</Badge> : day === yesterdayKey ? <Badge>I går</Badge> : null}
              <span className="ml-auto text-sm text-text-3">{pluralize(entries.length, "afsnit", "afsnit")}</span>
            </div>
            <ul className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
              {groupCalendarDay(entries, (entry) => calendarBadge(entry, day > todayKey)).map((group) => <EpisodeTile key={group.key} group={group} />)}
            </ul>
          </section>
        ))}
      </div>
    </>
  )
}

/** One episode, or a show's episodes of the same day, as a picture with the state on it. */
function EpisodeTile({ group }: { group: CalendarGroup }) {
  const entry = group.first
  const wide = sizedArtwork(entry.backdrop_url, "w780")
  const tall = sizedArtwork(entry.poster_url, "w342")
  return (
    <li>
      <Link to={titleHref(entry.media_id)} className="group relative block h-36 overflow-hidden rounded-2xl bg-[#1d1d1f] shadow-card transition-shadow hover:shadow-lift">
        {wide ? <img src={wide} alt="" loading="lazy" className="absolute inset-0 size-full object-cover transition-transform duration-500 group-hover:scale-[1.03]" /> : tall ? <img src={tall} alt="" loading="lazy" className="absolute inset-0 size-full scale-110 object-cover opacity-70 blur-xl" /> : null}
        <div aria-hidden className="absolute inset-0 bg-gradient-to-t from-black/85 via-black/30 to-black/0" />
        <span className="absolute left-3 right-3 top-3 inline-flex max-w-max items-center gap-1.5 truncate rounded-full bg-black/55 px-2.5 py-1 text-[11px] font-semibold text-white backdrop-blur"><Dot tone={group.badge.tone} /><span className="truncate">{group.badge.text}</span></span>
        <div className="absolute inset-x-4 bottom-3 text-white">
          <div className="truncate text-base font-bold tracking-tight">{entry.media_title}</div>
          <div className="truncate text-xs text-white/85">{group.label}</div>
        </div>
      </Link>
    </li>
  )
}

/** States where nothing is happening yet because the episode has not been sent. */
const idleStates = new Set(["", "monitored", "waiting", "planned"])

/**
 * An episode whose day is ahead and that only waits is "Kommer". Any real
 * progress or problem keeps its own state, so nothing is hidden.
 */
export function calendarBadge(entry: Pick<APICalendarEntry, "workflow_state">, upcoming: boolean): { tone: ReturnType<typeof stateTone>; text: string } {
  if (upcoming && idleStates.has(entry.workflow_state ?? "")) return { tone: "neutral", text: "Kommer" }
  return { tone: stateTone(entry.workflow_state), text: stateLabel(entry.workflow_state) }
}

function shiftDay(day: string, delta: number): string {
  const date = new Date(`${day}T12:00:00`)
  date.setDate(date.getDate() + delta)
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`
}
