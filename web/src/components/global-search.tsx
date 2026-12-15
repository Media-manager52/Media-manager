import { useQuery } from "@tanstack/react-query"
import { Search, X } from "lucide-react"
import { useEffect, useId, useMemo, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent } from "react"
import { Link, useNavigate } from "react-router"

import { searchCatalogMedia } from "@/api/client"
import { Poster, sizedArtwork } from "@/components/poster"
import { cx } from "@/components/ui"
import { titleHref } from "@/lib/links"
import { usePlexModule } from "@/lib/modules"

function isApplePlatform(): boolean {
  if (typeof navigator === "undefined") return false
  return /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent)
}

/**
 * Search field at the top of every page: queries the server for matching
 * library titles so the full catalogue never has to be fetched just to search.
 * With `shortcut`, Ctrl+K (⌘K) or "/" jumps to it.
 */
export function GlobalSearch({ onNavigate, autoFocus = false, shortcut = false }: { onNavigate?: () => void; autoFocus?: boolean; shortcut?: boolean }) {
  const id = useId()
  const input = useRef<HTMLInputElement>(null)
  const plex = usePlexModule()
  const shortcutLabel = useMemo(() => (isApplePlatform() ? "⌘K" : "Ctrl K"), [])
  useEffect(() => {
    if (!shortcut) return
    const jump = (event: KeyboardEvent) => {
      if (!input.current?.offsetParent) return
      const target = event.target as HTMLElement | null
      const typing = target !== null && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName))
      if (((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") || (event.key === "/" && !typing)) {
        event.preventDefault()
        input.current?.focus()
      }
    }
    window.addEventListener("keydown", jump)
    return () => window.removeEventListener("keydown", jump)
  }, [shortcut])
  const navigate = useNavigate()
  const [value, setValue] = useState("")
  const [open, setOpen] = useState(autoFocus)
  const [activeIndex, setActiveIndex] = useState(-1)
  const needle = value.trim()
  const [debounced, setDebounced] = useState("")
  useEffect(() => {
    if (needle.length < 2) return
    const timer = window.setTimeout(() => setDebounced(needle), 150)
    return () => window.clearTimeout(timer)
  }, [needle])
  const activeQuery = needle.length >= 2 ? debounced : ""
  const search = useQuery({
    queryKey: ["media", "search", activeQuery],
    queryFn: ({ signal }) => searchCatalogMedia(activeQuery, 6, signal),
    staleTime: 30_000,
    refetchOnWindowFocus: false,
    enabled: open && activeQuery.length >= 2,
  })
  const matches = useMemo(() => (activeQuery === needle ? (search.data ?? []) : []), [activeQuery, needle, search.data])
  const showResults = open && needle.length >= 2
  const searching = activeQuery !== needle || search.isPending
  const navigableTargets = useMemo(() => {
    if (!showResults) return [] as string[]
    const list = matches.map((item) => titleHref(item.id))
    if (plex) {
      if (matches.length > 0) list.push(`/bibliotek?q=${encodeURIComponent(needle)}`)
      list.push(`/tilfoej?q=${encodeURIComponent(needle)}`)
    }
    return list
  }, [showResults, matches, needle, plex])
  const clampedActive = activeIndex >= 0 && activeIndex < navigableTargets.length ? activeIndex : -1
  const leave = () => {
    setOpen(false)
    setValue("")
    setDebounced("")
    setActiveIndex(-1)
    onNavigate?.()
  }
  const onSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (needle.length < 2) return
    if (clampedActive >= 0) {
      navigate(navigableTargets[clampedActive])
      leave()
      return
    }
    if (plex) navigate(`/bibliotek?q=${encodeURIComponent(needle)}`)
    else if (matches.length > 0) navigate(titleHref(matches[0].id))
    else return
    leave()
  }
  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      setOpen(false)
      setActiveIndex(-1)
      return
    }
    if (!showResults || navigableTargets.length === 0) return
    if (event.key === "ArrowDown") {
      event.preventDefault()
      setActiveIndex((current) => (current + 1) % navigableTargets.length)
    } else if (event.key === "ArrowUp") {
      event.preventDefault()
      setActiveIndex((current) => (current <= 0 ? navigableTargets.length - 1 : current - 1))
    }
  }
  const allLibraryIndex = plex && matches.length > 0 ? matches.length : -1
  const addNewIndex = plex ? (matches.length > 0 ? matches.length + 1 : 0) : -1
  return (
    <div
      className={cx("px-1", shortcut && "relative")}
      onBlur={(event) => { if (!event.currentTarget.contains(event.relatedTarget)) { setOpen(false); setActiveIndex(-1) } }}
      onKeyDown={onKeyDown}
    >
      <form role="search" onSubmit={onSubmit} className="relative">
        <label htmlFor={id} className="sr-only">Søg i dine titler</label>
        <Search aria-hidden className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-text-3" />
        <input
          ref={input}
          id={id}
          type="search"
          autoFocus={autoFocus}
          value={value}
          onFocus={() => setOpen(true)}
          onChange={(event) => { setValue(event.target.value); setOpen(true); setActiveIndex(-1) }}
          placeholder="Søg i dine titler"
          autoComplete="off"
          aria-keyshortcuts={shortcut ? "Control+K /" : undefined}
          aria-activedescendant={clampedActive >= 0 ? `${id}-opt-${clampedActive}` : undefined}
          className={cx("h-10 w-full rounded-lg border border-line bg-surface pl-9 text-sm shadow-sm placeholder:text-text-3 lg:h-9", value ? "pr-12" : shortcut ? "pr-16" : "pr-3")}
        />
        {value ? (
          <button
            type="button"
            aria-label="Ryd søgning"
            onClick={() => { setValue(""); setDebounced(""); setActiveIndex(-1); input.current?.focus() }}
            className="absolute right-1 top-1/2 flex size-10 -translate-y-1/2 items-center justify-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text"
          >
            <X aria-hidden className="size-3.5" />
          </button>
        ) : shortcut ? (
          <kbd aria-hidden className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 rounded border border-line px-1.5 font-sans text-[11px] text-text-3">{shortcutLabel}</kbd>
        ) : null}
      </form>
      {showResults ? (
        <div className={cx("mt-2 overflow-hidden rounded-lg border border-line bg-surface text-sm shadow-card", shortcut && "absolute inset-x-0 z-40 shadow-lift")}>
          {searching ? <p role="status" className="px-3 py-2 text-text-2">Søger…</p> : null}
          {!searching && search.error ? <p role="alert" className="px-3 py-2 text-bad">Biblioteket kunne ikke søges. Prøv igen.</p> : null}
          {!searching && search.data && matches.length === 0 ? <p className="px-3 py-2 text-text-2">Ingen af dine titler passer.</p> : null}
          {matches.length > 0 ? (
            <ul aria-label="Fundne titler" className="divide-y divide-line">
              {matches.map((item, index) => (
                <li key={item.id} id={`${id}-opt-${index}`}>
                  <Link
                    to={titleHref(item.id)}
                    onClick={leave}
                    onMouseEnter={() => setActiveIndex(index)}
                    className={cx("flex items-center gap-2.5 px-3 py-2 transition-colors hover:bg-surface-2", clampedActive === index && "bg-surface-2")}
                  >
                    <Poster compact src={sizedArtwork(item.metadata?.poster_url, "w185")} title={item.title} kind={item.kind} className="w-8 shrink-0 rounded-md" />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-medium">{item.title}</span>
                      <span className="block truncate text-xs text-text-3">{[item.year, item.kind === "series" ? "Serie" : "Film"].filter(Boolean).join(" · ")}</span>
                    </span>
                  </Link>
                </li>
              ))}
            </ul>
          ) : null}
          {plex ? (
            <div className="flex flex-col border-t border-line">
              {matches.length > 0 ? (
                <Link
                  id={`${id}-opt-${allLibraryIndex}`}
                  to={`/bibliotek?q=${encodeURIComponent(needle)}`}
                  onClick={leave}
                  onMouseEnter={() => setActiveIndex(allLibraryIndex)}
                  className={cx("px-3 py-2 font-medium text-accent-strong hover:bg-surface-2", clampedActive === allLibraryIndex && "bg-surface-2")}
                >
                  Se alle i biblioteket
                </Link>
              ) : null}
              <Link
                id={`${id}-opt-${addNewIndex}`}
                to={`/tilfoej?q=${encodeURIComponent(needle)}`}
                onClick={leave}
                onMouseEnter={() => setActiveIndex(addNewIndex)}
                className={cx("px-3 py-2 font-medium text-accent-strong hover:bg-surface-2", clampedActive === addNewIndex && "bg-surface-2")}
              >
                Find &quot;{needle}&quot; som ny titel
              </Link>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
