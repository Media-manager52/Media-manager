import { keepPreviousData, useInfiniteQuery, useQuery } from "@tanstack/react-query"
import { ChevronRight, Plus, SearchCheck } from "lucide-react"
import { useMemo, useState } from "react"
import { Link, useSearchParams } from "react-router"

import { clampSearchText, loadLibraryGaps, loadLibraryPage, loadLibraryRoots, maxSearchText, type APILibraryEntry, type APIMediaStatus } from "@/api/client"
import { Poster, sizedArtwork } from "@/components/poster"
import { Button, Card, Dot, Empty, ErrorBox, PageHeader, SearchField, Segmented, Skeleton } from "@/components/ui"
import { formatDateTime, formatNumber } from "@/format"
import { isLibraryStatus, libraryFolders, libraryKindParam, librarySortParam, librarySorts, libraryStatusParam, tileStatus, type LibraryKind as Kind, type LibrarySort as Sort, type LibraryStatus as Status } from "@/lib/library-filter"
import { titleHref } from "@/lib/links"
import { useDebounced } from "@/lib/use-debounced"

const pageSize = 120
const kinds: Kind[] = ["alle", "film", "serier"]

/** A new `?q=` from the search field in the menu starts the page over with that search. */
export function LibraryPage() {
  const [params] = useSearchParams()
  return <LibraryView key={params.get("q") ?? ""} />
}

function LibraryView() {
  const [params, setParams] = useSearchParams()
  const kind = (kinds.includes((params.get("type") ?? "") as Kind) ? params.get("type") : "alle") as Kind
  const sort = (librarySorts.includes(params.get("sort") as Sort) ? params.get("sort") : "titel") as Sort
  const folder = params.get("mappe") ?? ""
  const status = (isLibraryStatus(params.get("status") ?? "") ? params.get("status") : "alle") as Status
  const [search, setSearch] = useState(() => clampSearchText(params.get("q") ?? ""))
  const needle = clampSearchText(search.trim())
  const debouncedSearch = useDebounced(needle, 200)
  const roots = useQuery({ queryKey: ["settings", "roots"], queryFn: ({ signal }) => loadLibraryRoots(signal), staleTime: 60_000 })
  // One server-side page at a time: the browser never loads the whole library.
  const library = useInfiniteQuery({
    queryKey: ["media", "library", kind, sort, status, folder, debouncedSearch],
    queryFn: ({ pageParam, signal }) => loadLibraryPage({
      q: debouncedSearch || undefined,
      kind: libraryKindParam(kind),
      status: libraryStatusParam(status),
      folder: folder || undefined,
      sort: librarySortParam(sort),
      limit: pageSize,
      offset: pageParam,
    }, signal),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined),
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: 60_000,
  })
  const page = library.data?.pages[0]
  const items = useMemo(() => library.data?.pages.flatMap((entry) => entry.items) ?? [], [library.data])
  const folders = useMemo(() => libraryFolders(roots.data ?? [], kind, page?.folders ?? []), [roots.data, kind, page?.folders])
  const kindCounts = page?.kind_counts ?? { all: 0, movies: 0, series: 0 }
  const statusCounts = page?.status_counts ?? { all: 0, missing: 0, attention: 0, not_fetched: 0 }
  const unknown = page?.unknown ?? 0
  const total = page?.total ?? 0
  const headerTotal = kind === "film" ? kindCounts.movies : kind === "serier" ? kindCounts.series : kindCounts.all
  const hasUsableData = library.data !== undefined && !library.isPlaceholderData
  const showFullError = library.isError && !hasUsableData
  const showLoaded = !showFullError && library.data !== undefined
  const hasFilters = status !== "alle" || Boolean(folder) || needle.length > 0

  const update = (key: string, value: string, fallback: string) => {
    const next = new URLSearchParams(params)
    if (value === fallback) next.delete(key)
    else next.set(key, value)
    setParams(next, { replace: true })
  }
  const clearFilters = () => {
    const next = new URLSearchParams(params)
    next.delete("status")
    next.delete("mappe")
    next.delete("q")
    setParams(next, { replace: true })
    setSearch("")
  }
  const retryLibrary = () => {
    if (library.isFetchNextPageError) void library.fetchNextPage()
    else void library.refetch()
  }

  const heading = kind === "film" ? "Film" : kind === "serier" ? "Serier" : "Bibliotek"
  return (
    <>
      <PageHeader
        title={heading}
        eyebrow={kind === "alle" ? undefined : <Link to="/bibliotek" className="inline-flex min-h-10 items-center hover:text-text hover:underline">Bibliotek</Link>}
        description={page ? `${formatNumber(headerTotal)} ${kind === "film" ? "film" : kind === "serier" ? (headerTotal === 1 ? "serie" : "serier") : "film og serier"}, som Media Manager kender.` : "Alle film og serier, som Media Manager kender."}
        actions={<><Link to="/bibliotek/mangler" className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-line bg-surface-2 px-3.5 text-sm font-medium text-text hover:border-line-strong hover:bg-surface-3"><SearchCheck aria-hidden className="size-4" />Find manglende</Link><Link to="/tilfoej" className="inline-flex min-h-10 items-center gap-2 rounded-lg bg-text px-3.5 text-sm font-semibold text-bg hover:opacity-90"><Plus aria-hidden className="size-4" />Tilføj titel</Link></>}
      />
      <div className="mb-4 flex flex-wrap items-center gap-2.5">
        <div className="lg:hidden">
          <Segmented
            label="Type"
            value={kind}
            onChange={(value) => update("type", value, "alle")}
            options={[
              { value: "alle", label: "Alle", count: kindCounts.all || undefined },
              { value: "film", label: "Film", count: kindCounts.movies || undefined },
              { value: "serier", label: "Serier", count: kindCounts.series || undefined },
            ]}
          />
        </div>
        <Segmented
          label="Status"
          value={status}
          onChange={(value) => update("status", value, "alle")}
          options={[
            { value: "alle", label: "Alle" },
            { value: "mangler", label: "Mangler noget", count: statusCounts.missing || undefined },
            { value: "handling", label: "Kræver handling", count: statusCounts.attention || undefined },
            { value: "ikke-hentet", label: "Ikke hentet", count: statusCounts.not_fetched || undefined },
          ]}
        />
        <div className="flex w-full flex-wrap items-center gap-2.5 xl:ml-auto xl:w-auto">
          <SearchField value={search} onChange={setSearch} placeholder="Søg i titler og originaltitler" label="Søg i biblioteket" maxLength={maxSearchText} />
          {folders.length > 0 || folder ? (
            <label className="flex items-center gap-2 text-sm text-text-2">
              Mappe
              <select value={folder} onChange={(event) => update("mappe", event.target.value, "")} className="h-9 max-w-48 rounded-lg border border-line bg-surface px-2 text-text">
                <option value="">Alle mapper</option>
                {folder && !folders.some((entry) => entry.id === folder) ? <option value={folder}>Valgt mappe</option> : null}
                {folders.map((entry) => <option key={entry.id} value={entry.id}>{entry.name} ({formatNumber(entry.count)})</option>)}
              </select>
            </label>
          ) : null}
          <label className="flex items-center gap-2 text-sm text-text-2">
            Sortér
            <select value={sort} onChange={(event) => update("sort", event.target.value, "titel")} className="h-9 rounded-lg border border-line bg-surface px-2 text-text">
              <option value="titel">Titel</option>
              <option value="senest-tilfoejet">Senest tilføjet</option>
              <option value="aar-nyeste">År, nyeste først</option>
              <option value="aar-aeldste">År, ældste først</option>
            </select>
          </label>
        </div>
      </div>
      <GapsNote kind={kind} />
      {library.error ? (
        <div className="mb-4 space-y-2">
          <p className="text-sm text-warn">
            {hasUsableData
              ? "Kunne ikke opdatere biblioteket. De titler, der allerede er hentet, bliver vist."
              : "Titlernes status er ukendt. Prøv igen for at se, hvad der mangler."}
          </p>
          <ErrorBox error={library.error} retry={retryLibrary} />
        </div>
      ) : null}
      {showFullError && (folder || sort === "senest-tilfoejet" || status !== "alle") ? <p role="status" className="mb-4 text-sm text-warn">Mappe, status og "Senest tilføjet" kræver titlernes status, som ikke kunne hentes.</p> : null}
      {showLoaded ? (
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2 text-xs text-text-3">
          <div className="flex flex-wrap items-center gap-2">
            {hasFilters ? <span className="font-medium text-text-2">Viser {formatNumber(total)} af {formatNumber(headerTotal)}</span> : null}
            {hasFilters ? <Button variant="ghost" className="h-7 text-xs text-accent-strong" onClick={clearFilters}>Ryd filtre</Button> : null}
          </div>
          {library.dataUpdatedAt ? (
            <div className="flex flex-wrap items-center gap-2">
              <span role="status">Status kontrolleret {formatDateTime(new Date(library.dataUpdatedAt).toISOString())}.</span>
              <Button variant="ghost" className="h-7 text-xs" busy={library.isFetching} onClick={() => void library.refetch()}>Kontrollér igen</Button>
            </div>
          ) : null}
        </div>
      ) : null}
      {showLoaded && unknown > 0 ? <p role="status" className="mb-4 text-sm text-warn">Status mangler for {formatNumber(unknown)} titler. Filteret viser kun titler med kendt status.</p> : null}
      {showLoaded && sort === "senest-tilfoejet" ? <p className="mb-4 text-xs text-text-3">Titler med en fil står først, den nyeste øverst. Titler uden fil står til sidst.</p> : null}
      {library.isPending ? <PosterGridSkeleton /> : null}
      {showLoaded && items.length === 0 && folder ? (
        <Card>
          <Empty title="Ingen titler i den mappe passer">
            <p>Vælg en anden mappe, eller ryd de andre filtre.</p>
            <div className="mt-3"><Button onClick={clearFilters}>Ryd filtre</Button></div>
          </Empty>
        </Card>
      ) : null}
      {showLoaded && items.length === 0 && !folder && (status === "alle" || unknown === 0) ? (
        <Card>
          <Empty title={status !== "alle" && !needle ? statusEmpty[status] : needle ? "Ingen titler passer til søgningen" : kindCounts.all > 0 ? (kind === "film" ? "Ingen film endnu" : "Ingen serier endnu") : "Biblioteket er tomt"}>
            <p>{needle ? "Prøv et andet ord, eller tilføj titlen." : kindCounts.all > 0 ? "Tilføj en titel, eller vælg en anden type." : "Tilføj din første film eller serie."}</p>
            {hasFilters ? <div className="mt-3"><Button onClick={clearFilters}>Ryd filtre</Button></div> : null}
          </Empty>
        </Card>
      ) : null}
      {showLoaded ? (
        <ul className="grid grid-cols-[repeat(auto-fill,minmax(8.5rem,1fr))] gap-x-4 gap-y-7 sm:grid-cols-[repeat(auto-fill,minmax(10rem,1fr))] sm:gap-x-5">
          {items.map((item) => <PosterTile key={item.id} item={item} status={item.status} />)}
        </ul>
      ) : null}
      {showLoaded && library.hasNextPage ? (
        <div className="mt-8 flex justify-center">
          <Button busy={library.isFetchingNextPage} onClick={() => void library.fetchNextPage()}>Vis flere ({formatNumber(total - items.length)} tilbage)</Button>
        </div>
      ) : null}
    </>
  )
}

const statusEmpty: Record<Exclude<Status, "alle">, string> = {
  mangler: "Intet mangler. Alt, der ventes på, ligger i Plex.",
  handling: "Intet kræver din handling.",
  "ikke-hentet": "Alle titler har noget i Plex eller er i gang.",
}

function PosterTile({ item, status }: { item: APILibraryEntry; status?: APIMediaStatus }) {
  const state = tileStatus(status, item.kind)
  return (
    <li className="[content-visibility:auto] [contain-intrinsic-size:auto_300px]">
      <Link to={titleHref(item.id)} className="group block">
        <div className="relative overflow-hidden rounded-xl shadow-poster transition duration-200 group-hover:-translate-y-1 group-hover:shadow-lift">
          <Poster src={sizedArtwork(item.metadata?.poster_url, "w342")} title={item.title} kind={item.kind} />
          {state ? (
            <span className="absolute bottom-2 left-2 inline-flex max-w-[calc(100%-1rem)] items-center gap-1.5 rounded-full bg-black/75 px-2 py-0.5 text-[11px] font-medium text-white shadow-sm backdrop-blur-sm">
              <Dot tone={state.tone} />
              <span className="truncate">{state.text}</span>
            </span>
          ) : null}
        </div>
        <div className="mt-2.5 line-clamp-2 text-sm font-semibold leading-snug tracking-tight group-hover:underline">{item.title}</div>
        <div className="mt-0.5 text-xs text-text-3">{[item.year, item.kind === "series" ? "Serie" : "Film"].filter(Boolean).join(" · ")}</div>
      </Link>
    </li>
  )
}

/**
 * A quiet note above the posters when the library has seasons or films that
 * are not followed yet; adding them stays a click on Find manglende.
 */
function GapsNote({ kind }: { kind: Kind }) {
  const gaps = useQuery({ queryKey: ["media", "gaps"], queryFn: ({ signal }) => loadLibraryGaps(signal), staleTime: 5 * 60_000, retry: false })
  if (!gaps.data) return null
  const series = kind === "film" ? 0 : gaps.data.series.filter((entry) => entry.new_seasons.length > 0).length
  const movies = kind === "serier" ? 0 : gaps.data.movies.length
  if (series === 0 && movies === 0) return null
  const parts = [
    series ? `${formatNumber(series)} ${series === 1 ? "serie har nye sæsoner" : "serier har nye sæsoner"}, som du ikke følger endnu` : "",
    movies ? `${formatNumber(movies)} film har ingen fil og intet arbejde i gang` : "",
  ].filter(Boolean)
  return (
    <div className="mb-6 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-2xl border border-line bg-surface-2 px-4 py-3 text-sm">
      <SearchCheck aria-hidden className="size-4 shrink-0 text-accent-strong" />
      <p className="min-w-0 flex-1 text-text-2">{parts.join(", og ")}. Du vælger selv, hvad der skal hentes.</p>
      <Link to={`/bibliotek/mangler${series === 0 && movies > 0 ? "?vis=film" : ""}`} className="inline-flex min-h-10 w-full items-center gap-1 pl-8 font-medium text-accent-strong hover:underline sm:w-auto sm:pl-0">Se hvad der mangler<ChevronRight aria-hidden className="size-4" /></Link>
    </div>
  )
}

function PosterGridSkeleton() {
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(8.5rem,1fr))] gap-x-4 gap-y-6 sm:grid-cols-[repeat(auto-fill,minmax(10rem,1fr))]">
      {Array.from({ length: 18 }, (_, index) => (
        <div key={index}>
          <Skeleton className="aspect-[2/3] rounded-xl" />
          <Skeleton className="mt-2.5 h-4 w-3/4" />
          <Skeleton className="mt-1.5 h-3 w-1/2" />
        </div>
      ))}
    </div>
  )
}
