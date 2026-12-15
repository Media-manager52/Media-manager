import { useQuery } from "@tanstack/react-query"
import {
  Activity, AlertTriangle, Bug, CalendarDays, Clapperboard, FileStack, Film, Gauge, Home, Inbox, Layers, LibraryBig, ListChecks, ListPlus, Menu, MessageSquareWarning, Monitor, Moon, PlayCircle, Plus, Radio, Search, SearchCheck, Server, Settings, Sun, Tv, X,
} from "lucide-react"
import { Suspense, useEffect, useRef, useState, type ReactNode } from "react"
import { Link, NavLink, Outlet, useLocation } from "react-router"

import { loadDashboard, loadLivePlayback, loadSupportTickets } from "@/api/client"
import { usePlexModule } from "@/lib/modules"
import { GlobalSearch } from "@/components/global-search"
import { PageBoundary } from "@/components/page-boundary"
import { cx, ListSkeleton } from "@/components/ui"
import { formatNumber } from "@/format"
import { playbackPollInterval } from "@/lib/playback"

type NavItem = {
  to: string
  label: string
  icon: typeof Home
  end?: boolean
  badge?: "attention" | "live" | "reports"
  count?: "movies" | "series"
  type?: string
  /** Part of the optional Plex library module (Indstillinger → Moduler). */
  plex?: boolean
}
type NavGroup = { label?: string; items: NavItem[] }

const groups: NavGroup[] = [
  { items: [
    { to: "/", label: "Oversigt", icon: Home, end: true },
    { to: "/afspilning", label: "Afspilning", icon: PlayCircle, badge: "live" },
    { to: "/fejlrapporter", label: "Fejlrapporter", icon: MessageSquareWarning, badge: "reports" },
    { to: "/kataloger", label: "Kataloger", icon: Clapperboard },
    { to: "/klargoering", label: "Klargøring", icon: Gauge },
  ] },
  { label: "Bibliotek", items: [
    { to: "/bibliotek", label: "Alle titler", icon: LibraryBig, end: true, type: "", plex: true },
    { to: "/bibliotek?type=film", label: "Film", icon: Film, end: true, type: "film", count: "movies", plex: true },
    { to: "/bibliotek?type=serier", label: "Serier", icon: Tv, end: true, type: "serier", count: "series", plex: true },
    { to: "/bibliotek/mangler", label: "Find manglende", icon: SearchCheck, plex: true },
    { to: "/bibliotek/filer", label: "Filer", icon: FileStack, plex: true },
    { to: "/bibliotek/samlinger", label: "Titelsamlinger", icon: Layers, plex: true },
    { to: "/tilfoej", label: "Tilføj", icon: Plus, plex: true },
    { to: "/kalender", label: "Kalender", icon: CalendarDays, plex: true },
  ] },
  { label: "Opgaver", items: [
    { to: "/handling", label: "Kræver handling", icon: AlertTriangle, badge: "attention", plex: true },
    { to: "/anmodninger", label: "Anmodninger", icon: Inbox, plex: true },
    { to: "/arbejde", label: "Arbejde", icon: Activity, plex: true },
    { to: "/lister", label: "Lister", icon: ListPlus, plex: true },
  ] },
  { label: "Drift", items: [
    { to: "/fejl", label: "Fejllog", icon: Bug },
    { to: "/kilder", label: "Kilder", icon: Radio },
    { to: "/indstillinger", label: "Indstillinger", icon: Settings },
    { to: "/system", label: "System", icon: Server },
    { to: "/kom-i-gang", label: "Kom i gang", icon: ListChecks },
  ] },
]

const mobileBarPlex: NavItem[] = [
  { to: "/", label: "Oversigt", icon: Home, end: true },
  { to: "/bibliotek", label: "Bibliotek", icon: Clapperboard },
  { to: "/handling", label: "Kræver handling", icon: AlertTriangle, badge: "attention" },
  { to: "/anmodninger", label: "Anmodninger", icon: Inbox },
]

const mobileBarStreaming: NavItem[] = [
  { to: "/", label: "Oversigt", icon: Home, end: true },
  { to: "/afspilning", label: "Afspilning", icon: PlayCircle, badge: "live" },
  { to: "/fejlrapporter", label: "Rapporter", icon: MessageSquareWarning, badge: "reports" },
  { to: "/kataloger", label: "Kataloger", icon: Clapperboard },
]


function visibleGroups(plex: boolean): NavGroup[] {
  return groups.map((group) => ({ ...group, items: group.items.filter((item) => plex || !item.plex) })).filter((group) => group.items.length > 0)
}

type Counts = { attention?: number; movies?: number; series?: number; live?: number; reports?: number }

function useCounts(): Counts {
  const { data } = useQuery({ queryKey: ["dashboard"], queryFn: ({ signal }) => loadDashboard(signal), refetchInterval: 60_000 })
  const playback = useQuery({
    queryKey: ["playback", "live"],
    queryFn: ({ signal }) => loadLivePlayback(signal),
    refetchInterval: (state) => playbackPollInterval(state.state.data?.live.length ?? 0, "card"),
    refetchIntervalInBackground: false,
  })
  const reports = useQuery({ queryKey: ["support", "open"], queryFn: ({ signal }) => loadSupportTickets("open", signal), refetchInterval: 60_000 })
  return {
    reports: reports.data?.length,
    attention: data?.counts.needs_attention,
    movies: data?.counts.movies,
    series: data?.counts.series,
    live: playback.data?.live.length,
  }
}

/** A library entry is current only for its own ?type=, so Film and Serier never light up together. */
function libraryEntryActive(item: NavItem, pathname: string, search: string): boolean {
  return pathname === "/bibliotek" && (new URLSearchParams(search).get("type") ?? "") === item.type
}

function NavEntry({ item, counts, onNavigate }: { item: NavItem; counts: Counts; onNavigate?: () => void }) {
  const Icon = item.icon
  const location = useLocation()
  const countValue = item.count ? counts[item.count] : undefined
  return (
    <NavLink
      to={item.to}
      end={item.end}
      onClick={onNavigate}
      className={({ isActive }) => {
        const active = item.type !== undefined
          ? libraryEntryActive(item, location.pathname, location.search)
          : isActive
        return cx(
          "group relative flex min-h-10 items-center gap-2.5 rounded-xl px-3 text-sm transition-all",
          active
            ? "bg-accent-soft/80 font-semibold text-text shadow-[inset_0_0_0_1px_color-mix(in_srgb,var(--accent)_22%,transparent)] before:absolute before:bottom-2 before:left-1 before:top-2 before:w-0.5 before:rounded-full before:bg-accent"
            : "font-medium text-text-2 hover:bg-surface-2/80 hover:text-text",
        )
      }}
    >
      {({ isActive }) => {
        const active = item.type !== undefined
          ? libraryEntryActive(item, location.pathname, location.search)
          : isActive
        return (
          <>
            <Icon aria-hidden className={cx("size-4 shrink-0 transition-colors", active ? "text-accent-strong" : "text-text-3 group-hover:text-text")} />
            <span className="flex-1 truncate">{item.label}</span>
            {item.badge === "live" && counts.live ? (
              <span className="tabular inline-flex items-center gap-1 rounded-full bg-good-soft px-2 py-0.5 text-xs font-semibold text-good">
                <span aria-hidden className="size-1.5 rounded-full bg-good animate-pulse" />
                {formatNumber(counts.live)}
              </span>
            ) : null}
            {item.badge === "reports" && counts.reports ? (
              <span className="tabular rounded-full bg-warn-soft px-2 py-0.5 text-xs font-semibold text-warn">{formatNumber(counts.reports)}<span className="sr-only"> åbne</span></span>
            ) : null}
            {item.badge === "attention" && counts.attention ? (
              <span className="tabular rounded-full bg-warn-soft px-2 py-0.5 text-xs font-semibold text-warn">{formatNumber(counts.attention)}</span>
            ) : null}
            {item.count && countValue !== undefined ? (
              <span className="tabular rounded-md bg-surface-2 px-1.5 py-0.5 text-[11px] font-medium text-text-3">{formatNumber(countValue)}</span>
            ) : null}
          </>
        )
      }}
    </NavLink>
  )
}

type Theme = "system" | "light" | "dark"

function readTheme(): Theme {
  try {
    const value = localStorage.getItem("mm-theme")
    return value === "light" || value === "dark" ? value : "system"
  } catch {
    return "system"
  }
}

function ThemeSwitch() {
  const [theme, setTheme] = useState<Theme>(readTheme)
  useEffect(() => {
    if (theme === "system") delete document.documentElement.dataset.theme
    else document.documentElement.dataset.theme = theme
    try {
      if (theme === "system") localStorage.removeItem("mm-theme")
      else localStorage.setItem("mm-theme", theme)
    } catch { /* storage blocked: the choice lasts for this page only */ }
  }, [theme])
  const options: Array<{ value: Theme; label: string; icon: typeof Sun }> = [
    { value: "light", label: "Lyst tema", icon: Sun },
    { value: "system", label: "Følg systemet", icon: Monitor },
    { value: "dark", label: "Mørkt tema", icon: Moon },
  ]
  return (
    <div role="radiogroup" aria-label="Tema" className="flex gap-1 rounded-xl border border-line/70 bg-surface-2/80 p-1">
      {options.map(({ value, label, icon: Icon }) => (
        <button
          key={value}
          type="button"
          role="radio"
          aria-checked={theme === value}
          aria-label={label}
          title={label}
          onClick={() => setTheme(value)}
          className={cx("flex min-h-10 flex-1 items-center justify-center rounded-lg transition-colors", theme === value ? "bg-surface text-text shadow-sm" : "text-text-3 hover:text-text")}
        >
          <Icon aria-hidden className="size-3.5" />
        </button>
      ))}
    </div>
  )
}

function Brand() {
  return (
    <div className="flex items-center gap-3 px-2 pt-0.5">
      <div className="flex size-8 shrink-0 items-center justify-center rounded-xl border border-line bg-surface p-1 shadow-sm">
        <img src="/favicon.svg" alt="" className="size-6" />
      </div>
      <div className="min-w-0">
        <div className="truncate text-[15px] font-semibold leading-tight tracking-tight">Media Manager</div>
        <div className="truncate text-[11px] font-medium text-text-3">Medieserver</div>
      </div>
    </div>
  )
}

function Sidebar({ counts, onNavigate }: { counts: Counts; onNavigate?: () => void }) {
  const plex = usePlexModule()
  return (
    <nav aria-label="Hovedmenu" className="flex h-full flex-col gap-5 overflow-y-auto px-3 py-4">
      <Brand />
      {visibleGroups(plex).map((group, index) => (
        <div key={group.label ?? index} className="flex flex-col gap-0.5">
          {group.label ? <div className="px-3 pb-1 text-[11px] font-semibold uppercase tracking-wider text-text-3">{group.label}</div> : null}
          {group.items.map((item) => <NavEntry key={item.to} item={item} counts={counts} onNavigate={onNavigate} />)}
        </div>
      ))}
      <div className="mt-auto border-t border-line/70 px-1 pt-3">
        <ThemeSwitch />
      </div>
    </nav>
  )
}

export function AppShell({ children }: { children?: ReactNode }) {
  const counts = useCounts()
  const plex = usePlexModule()
  const [drawer, setDrawer] = useState(false)
  const [searching, setSearching] = useState(false)
  const drawerRef = useRef<HTMLDivElement>(null)
  const closeDrawerRef = useRef<HTMLButtonElement>(null)
  const returnFocusRef = useRef<HTMLElement | null>(null)
  const location = useLocation()
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [location.pathname])
  useEffect(() => {
    if (!drawer) return
    returnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    closeDrawerRef.current?.focus()
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setDrawer(false)
        return
      }
      if (event.key !== "Tab" || !drawerRef.current) return
      const focusables = drawerRef.current.querySelectorAll<HTMLElement>(
        "a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex=\"-1\"])",
      )
      if (focusables.length === 0) return
      const first = focusables[0]
      const last = focusables[focusables.length - 1]
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault()
        last.focus()
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault()
        first.focus()
      }
    }
    window.addEventListener("keydown", onKeyDown)
    return () => {
      window.removeEventListener("keydown", onKeyDown)
      if (returnFocusRef.current?.isConnected) returnFocusRef.current.focus()
    }
  }, [drawer])
  return (
    <div className="min-h-dvh">
      <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-50 focus:rounded-lg focus:bg-surface focus:px-3 focus:py-2">
        Spring til indhold
      </a>
      <aside className="fixed inset-y-0 left-0 hidden w-60 border-r border-line bg-sidebar lg:block">
        <Sidebar counts={counts} />
      </aside>
      {drawer ? (
        <div className="fixed inset-0 z-40 lg:hidden">
          <div className="absolute inset-0 bg-black/50 backdrop-blur-[1px]" onClick={() => setDrawer(false)} aria-hidden />
          <div ref={drawerRef} role="dialog" aria-modal="true" aria-label="Menu" className="absolute inset-y-0 left-0 w-72 max-w-[85vw] overflow-y-auto border-r border-line bg-sidebar shadow-lift">
            <button ref={closeDrawerRef} type="button" onClick={() => setDrawer(false)} aria-label="Luk menu" className="absolute right-3 top-3 inline-flex size-10 items-center justify-center rounded-lg text-text-3 hover:bg-surface-2 hover:text-text">
              <X className="size-5" />
            </button>
            <Sidebar counts={counts} onNavigate={() => setDrawer(false)} />
          </div>
        </div>
      ) : null}
      <div className="lg:pl-60">
        <header className="sticky top-0 z-30 flex h-14 items-center gap-2 border-b border-line bg-bg/90 px-4 backdrop-blur lg:hidden">
          <button type="button" onClick={() => setDrawer(true)} aria-label="Åbn menu" className="-ml-2 rounded-lg p-2.5 text-text-2 hover:text-text">
            <Menu className="size-5" />
          </button>
          <img src="/favicon.svg" alt="" className="size-6" />
          <span className="flex-1 truncate font-semibold tracking-tight">Media Manager</span>
          {counts.live ? (
            <Link
              to="/afspilning"
              aria-label={`${formatNumber(counts.live)} ser lige nu`}
              className="tabular inline-flex h-10 items-center gap-1.5 rounded-full bg-good-soft px-3 text-xs font-semibold text-good"
            >
              <span aria-hidden className="size-2 rounded-full bg-good animate-pulse" />
              {formatNumber(counts.live)}
            </Link>
          ) : null}
          <button type="button" onClick={() => setSearching((value) => !value)} aria-label={searching ? "Luk søgning" : "Søg i dine titler"} aria-expanded={searching} className="-mr-2 rounded-lg p-2.5 text-text-2 hover:text-text">
            {searching ? <X className="size-5" /> : <Search className="size-5" />}
          </button>
        </header>
        <header className="sticky top-0 z-30 hidden h-14 grid-cols-[1fr_minmax(0,28rem)_1fr] items-center gap-4 border-b border-line bg-bg/90 px-10 backdrop-blur lg:grid">
          <div />
          <div className="w-full">
            <GlobalSearch shortcut />
          </div>
          <div className="flex justify-end">
            {plex ? (
              <Link to="/tilfoej" className="inline-flex min-h-10 items-center gap-1.5 rounded-lg border border-line bg-surface px-3 text-xs font-semibold text-text hover:bg-surface-2">
                <Plus aria-hidden className="size-3.5" />
                Tilføj titel
              </Link>
            ) : null}
          </div>
        </header>
        {searching ? (
          <div className="sticky top-14 z-30 border-b border-line bg-bg px-3 py-3 lg:hidden">
            <GlobalSearch autoFocus onNavigate={() => setSearching(false)} />
          </div>
        ) : null}
        <main id="main" className="mx-auto w-full max-w-7xl px-4 pb-28 pt-6 sm:px-6 lg:px-10 lg:pb-12 lg:pt-8">
          <Suspense fallback={<div className="rounded-2xl border border-line bg-surface"><ListSkeleton rows={6} /></div>}>
            <PageBoundary resetKey={location.key}>{children ?? <Outlet />}</PageBoundary>
          </Suspense>
        </main>
      </div>
      <nav aria-label="Genveje" className="fixed inset-x-0 bottom-0 z-30 grid grid-cols-5 border-t border-line bg-surface/95 pb-[env(safe-area-inset-bottom)] backdrop-blur lg:hidden">
        {(plex ? mobileBarPlex : mobileBarStreaming).map((item) => {
          const Icon = item.icon
          const badgeCount = item.badge === "live" ? counts.live : item.badge === "attention" ? counts.attention : item.badge === "reports" ? counts.reports : undefined
          return (
            <NavLink key={item.to} to={item.to} end={item.end} className={({ isActive }) => cx("relative flex h-14 flex-col items-center justify-center gap-0.5 text-[11px] font-medium", isActive ? "text-accent-strong" : "text-text-2")}>
              <Icon aria-hidden className="size-5" />
              <span className="max-w-full truncate px-1">{({ "Kræver handling": "Handling", Anmodninger: "Ønsker" } as Record<string, string>)[item.label] ?? item.label}</span>
              {badgeCount ? (
                <span className={cx("tabular absolute right-[calc(50%-1.4rem)] top-1.5 rounded-full px-1 text-[10px] font-semibold", item.badge === "live" ? "bg-good text-bg" : "bg-warn text-bg")}>
                  {badgeCount}
                </span>
              ) : null}
            </NavLink>
          )
        })}
        <button type="button" onClick={() => setDrawer(true)} className="flex h-14 flex-col items-center justify-center gap-0.5 text-[11px] font-medium text-text-2">
          <Menu aria-hidden className="size-5" />
          Mere
        </button>
      </nav>
    </div>
  )
}
