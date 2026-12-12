import { useQuery } from "@tanstack/react-query"
import { Search } from "lucide-react"
import { useEffect, useId, useRef, useState, type FormEvent } from "react"
import { Link, useNavigate } from "react-router"

import { searchCatalogMedia } from "@/api/client"
import { Poster, sizedArtwork } from "@/components/poster"
import { cx } from "@/components/ui"
import { titleHref } from "@/lib/links"

/**
 * Search field at the top of every page: queries the server for matching
 * library titles so the full catalogue never has to be fetched just to search.
 * With `shortcut`, Ctrl+K (⌘K) or "/" jumps to it.
 */
export function GlobalSearch({ onNavigate, autoFocus = false, shortcut = false }: { onNavigate?: () => void; autoFocus?: boolean; shortcut?: boolean }) {
  const id = useId()
  const input = useRef<HTMLInputElement>(null)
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
  const matches = activeQuery === needle ? (search.data ?? []) : []
  const leave = () => {
    setOpen(false)
    setValue("")
    setDebounced("")
    onNavigate?.()
  }
  const onSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (needle.length < 2) return
    navigate(`/bibliotek?q=${encodeURIComponent(needle)}`)
    leave()
  }
  const showResults = open && needle.length >= 2
  const searching = activeQuery !== needle || search.isPending
  return (
    <div
      className={cx("px-1", shortcut && "relative")}
      onBlur={(event) => { if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false) }}
      onKeyDown={(event) => { if (event.key === "Escape") setOpen(false) }}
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
          onChange={(event) => { setValue(event.target.value); setOpen(true) }}
          placeholder="Søg i dine titler"
          autoComplete="off"
          aria-keyshortcuts={shortcut ? "Control+K /" : undefined}
          className={cx("h-10 w-full rounded-lg border border-line bg-surface pl-9 text-sm shadow-sm placeholder:text-text-3 lg:h-9", shortcut ? "pr-16" : "pr-3")}
        />
        {shortcut ? <kbd aria-hidden className="pointer-events-none absolute right-2.5 top-1/2 -translate-y-1/2 rounded border border-line px-1.5 font-sans text-[11px] text-text-3">Ctrl K</kbd> : null}
      </form>
      {showResults ? (
        <div className={cx("mt-2 rounded-lg border border-line bg-surface text-sm shadow-card", shortcut && "absolute inset-x-0 z-40 shadow-lift")}>
          {searching ? <p role="status" className="px-3 py-2 text-text-2">Søger…</p> : null}
          {!searching && search.error ? <p role="alert" className="px-3 py-2 text-bad">Biblioteket kunne ikke søges. Prøv igen.</p> : null}
          {!searching && search.data && matches.length === 0 ? <p className="px-3 py-2 text-text-2">Ingen af dine titler passer.</p> : null}
          {matches.length > 0 ? (
            <ul aria-label="Fundne titler" className="divide-y divide-line">
              {matches.map((item) => (
                <li key={item.id}>
                  <Link to={titleHref(item.id)} onClick={leave} className="flex items-center gap-2.5 px-3 py-2 hover:bg-surface-2">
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
          <div className="flex flex-col border-t border-line">
            {matches.length > 0 ? <Link to={`/bibliotek?q=${encodeURIComponent(needle)}`} onClick={leave} className="px-3 py-2 font-medium text-accent-strong hover:bg-surface-2">Se alle i biblioteket</Link> : null}
            <Link to={`/tilfoej?q=${encodeURIComponent(needle)}`} onClick={leave} className="px-3 py-2 font-medium text-accent-strong hover:bg-surface-2">Find "{needle}" som ny titel</Link>
          </div>
        </div>
      ) : null}
    </div>
  )
}
