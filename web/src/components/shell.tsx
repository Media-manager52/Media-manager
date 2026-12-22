import { useQuery } from "@tanstack/react-query"
import {
  Activity, AlertTriangle, BookOpen, Bug, CalendarDays, ChevronDown, Clapperboard, FileStack, Film, Gauge, HeartPulse, Home, Inbox, Layers, LibraryBig, ListChecks, ListPlus, Menu, MessageSquareWarning, Monitor, Moon, PlayCircle, Plus, Radio, Search, SearchCheck, Server, Settings, Sun, Tv, X,
} from "lucide-react"
import { Suspense, useEffect, useId, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react"
import { Link, NavLink, Outlet, useLocation } from "react-router"

import { loadDashboard, loadLivePlayback, loadSupportTickets } from "@/api/client"
import { usePlexModule } from "@/lib/modules"
import { AppearanceContext, designOptions, isDesign, radioNavigationIndex, type Design, type Theme } from "@/lib/appearance"
import { GlobalSearch } from "@/components/global-search"
import { PageBoundary } from "@/components/page-boundary"
import { cx, ListSkeleton } from "@/components/ui"
import { formatNumber } from "@/format"
import { playbackPollInterval } from "@/features/playback"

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
    { to: "/status", label: "Status", icon: HeartPulse },
    { to: "/fejl", label: "Fejllog", icon: Bug },
    { to: "/kilder", label: "Kilder", icon: Radio },
    { to: "/indstillinger", label: "Indstillinger", icon: Settings },
    { to: "/system", label: "System", icon: Server },
    { to: "/kom-i-gang", label: "Kom i gang", icon: ListChecks },
  ] },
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

function itemMatchesPath(item: NavItem, pathname: string, search: string): boolean {
  if (item.type !== undefined) return libraryEntryActive(item, pathname, search)
  const path = item.to.split("?")[0]
  if (item.end) return pathname === path
  return pathname === path || pathname.startsWith(`${path}/`)
}

type NavEntryVariant = "desktop" | "dropdown" | "menu"

function navEntryClass(variant: NavEntryVariant, active: boolean): string {
  if (variant === "desktop") {
    return cx(
      "inline-flex h-9 items-center gap-1 whitespace-nowrap rounded-[9px] px-0.5 text-[12px] transition-colors",
      active
        ? "bg-surface font-semibold text-text shadow-[inset_0_0_0_1px_var(--line),var(--shadow)]"
        : "font-medium text-text-2 hover:bg-surface/70 hover:text-text",
    )
  }
  if (variant === "dropdown") {
    return cx(
      "flex min-h-10 items-center gap-2.5 rounded-lg px-2.5 text-[13px] transition-colors",
      active ? "bg-surface-2 font-semibold text-text" : "font-medium text-text-2 hover:bg-surface-2 hover:text-text",
    )
  }
  return cx(
    "flex min-h-[46px] items-center gap-2.5 rounded-[10px] px-3 text-[14.5px] transition-colors",
    active ? "bg-surface-2 font-semibold text-text" : "font-medium text-text-2 hover:bg-surface-2 hover:text-text",
  )
}

function NavEntry({ item, counts, onNavigate, variant }: { item: NavItem; counts: Counts; onNavigate?: () => void; variant: NavEntryVariant }) {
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
        return cx(navEntryClass(variant, active), variant === "desktop" && "mm-nav-link")
      }}
    >
      {({ isActive }) => {
        const active = item.type !== undefined
          ? libraryEntryActive(item, location.pathname, location.search)
          : isActive
        return (
          <>
            <Icon
              aria-hidden
              className={cx(
                "size-4 shrink-0 transition-colors",
                variant === "desktop" && "mm-nav-icon hidden",
                active ? "text-accent-strong" : "text-text-3 group-hover:text-text",
              )}
            />
            <span className={variant === "desktop" ? "whitespace-nowrap" : "flex-1 truncate"}>{item.label}</span>
            {item.badge === "live" && counts.live ? (
              <span className="tabular inline-flex shrink-0 items-center gap-1 rounded-full bg-good-soft px-2 py-0.5 text-xs font-semibold text-good">
                <span aria-hidden className="size-1.5 rounded-full bg-good animate-pulse" />
                {formatNumber(counts.live)}
              </span>
            ) : null}
            {item.badge === "reports" && counts.reports ? (
              <span className="tabular shrink-0 rounded-full bg-warn-soft px-2 py-0.5 text-xs font-semibold text-warn">{formatNumber(counts.reports)}<span className="sr-only"> åbne</span></span>
            ) : null}
            {item.badge === "attention" && counts.attention ? (
              <span className="tabular shrink-0 rounded-full bg-warn-soft px-2 py-0.5 text-xs font-semibold text-warn">{formatNumber(counts.attention)}</span>
            ) : null}
            {item.count && countValue !== undefined ? (
              <span className="tabular shrink-0 rounded-md bg-surface-2 px-1.5 py-0.5 text-[11px] font-medium text-text-3">{formatNumber(countValue)}</span>
            ) : null}
          </>
        )
      }}
    </NavLink>
  )
}

function NavDropdown({ label, items, counts }: { label: string; items: NavItem[]; counts: Counts }) {
  const id = useId()
  const ref = useRef<HTMLDivElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const location = useLocation()
  const locationKey = `${location.pathname}${location.search}`
  const [openKey, setOpenKey] = useState<string | null>(null)
  const open = openKey === locationKey
  const close = () => setOpenKey(null)
  const active = items.some((item) => itemMatchesPath(item, location.pathname, location.search))

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: PointerEvent) => {
      if (!ref.current?.contains(event.target as Node)) close()
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return
      close()
      triggerRef.current?.focus()
    }
    document.addEventListener("pointerdown", onPointerDown)
    document.addEventListener("keydown", onKeyDown)
    return () => {
      document.removeEventListener("pointerdown", onPointerDown)
      document.removeEventListener("keydown", onKeyDown)
    }
  }, [open])

  return (
    <div ref={ref} className="mm-nav-dropdown relative">
      <button
        ref={triggerRef}
        type="button"
        aria-haspopup="true"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpenKey((current) => (current === locationKey ? null : locationKey))}
        className={cx(
          "mm-nav-link inline-flex h-9 items-center gap-0.5 whitespace-nowrap rounded-[9px] px-0.5 text-[12px] transition-colors",
          open || active
            ? "bg-surface font-semibold text-text shadow-[inset_0_0_0_1px_var(--line),var(--shadow)]"
            : "font-medium text-text-2 hover:bg-surface/70 hover:text-text",
        )}
      >
        {label}
        <ChevronDown aria-hidden className={cx("size-3 shrink-0 transition-transform", open && "rotate-180")} />
      </button>
      {open ? (
        <div id={id} className="absolute left-0 top-full z-50 mt-1.5 w-60 rounded-xl border border-line bg-surface p-1.5 shadow-lift">
          {items.map((item) => (
            <NavEntry key={item.to} item={item} counts={counts} variant="dropdown" onNavigate={close} />
          ))}
        </div>
      ) : null}
    </div>
  )
}

function readTheme(): Theme {
  try {
    const value = localStorage.getItem("mm-theme")
    return value === "light" || value === "dark" ? value : "system"
  } catch {
    return "system"
  }
}

function readDesign(): Design {
  try {
    const value = localStorage.getItem("mm-design")
    return isDesign(value) ? value : "nordisk"
  } catch {
    return "nordisk"
  }
}

function useThemeChoice() {
  const [theme, setTheme] = useState<Theme>(readTheme)
  useEffect(() => {
    if (theme === "system") delete document.documentElement.dataset.theme
    else document.documentElement.dataset.theme = theme
    try {
      if (theme === "system") localStorage.removeItem("mm-theme")
      else localStorage.setItem("mm-theme", theme)
    } catch { /* storage blocked: the choice lasts for this page only */ }
  }, [theme])
  return [theme, setTheme] as const
}

function ThemeSwitch({ theme, onChange, className, compact = false }: { theme: Theme; onChange: (theme: Theme) => void; className?: string; compact?: boolean }) {
  const options: Array<{ value: Theme; label: string; icon: typeof Sun }> = [
    { value: "light", label: "Lyst tema", icon: Sun },
    { value: "system", label: "Følg systemet", icon: Monitor },
    { value: "dark", label: "Mørkt tema", icon: Moon },
  ]
  const refs = useRef<Array<HTMLButtonElement | null>>([])
  const selected = options.findIndex((option) => option.value === theme)
  const choose = (index: number) => {
    const option = options[index]
    if (!option) return
    onChange(option.value)
    refs.current[index]?.focus()
  }
  const onKeyDown = (event: ReactKeyboardEvent<HTMLButtonElement>, index: number) => {
    const next = radioNavigationIndex(event.key, index, options.length)
    if (next === null) return
    event.preventDefault()
    choose(next)
  }
  return (
    <div role="radiogroup" aria-label="Tema" className={cx("flex rounded-[10px] border border-line bg-surface-2/70", compact ? "gap-0 p-0" : "gap-0.5 p-0.5", className)}>
      {options.map(({ value, label, icon: Icon }, index) => (
        <button
          key={value}
          ref={(node) => { refs.current[index] = node }}
          type="button"
          role="radio"
          aria-checked={theme === value}
          aria-label={label}
          title={label}
          tabIndex={theme === value || (selected < 0 && index === 0) ? 0 : -1}
          onKeyDown={(event) => onKeyDown(event, index)}
          onClick={() => onChange(value)}
          style={compact ? { minWidth: 36, minHeight: 36 } : undefined}
          className={cx("flex min-h-10 min-w-10 flex-1 items-center justify-center rounded-lg transition-colors", theme === value ? "bg-surface text-accent-strong shadow-sm ring-1 ring-accent-strong" : "text-text-3 hover:text-text")}
        >
          <Icon aria-hidden className="size-3.5" />
        </button>
      ))}
    </div>
  )
}

function DesignSwitch({ design, onChange, className, compact = false }: { design: Design; onChange: (design: Design) => void; className?: string; compact?: boolean }) {
  const icons = { nordisk: Layers, biograf: Clapperboard, redaktionelt: BookOpen } as const
  const refs = useRef<Array<HTMLButtonElement | null>>([])
  const selected = designOptions.findIndex((option) => option.value === design)
  const choose = (index: number) => {
    const option = designOptions[index]
    if (!option) return
    onChange(option.value)
    refs.current[index]?.focus()
  }
  const onKeyDown = (event: ReactKeyboardEvent<HTMLButtonElement>, index: number) => {
    const next = radioNavigationIndex(event.key, index, designOptions.length)
    if (next === null) return
    event.preventDefault()
    choose(next)
  }
  return (
    <div role="radiogroup" aria-label="Design" className={cx("flex rounded-[10px] border border-line bg-surface-2/70", compact ? "gap-0 p-0" : "gap-0.5 p-0.5", className)}>
      {designOptions.map(({ value, label }, index) => {
        const Icon = icons[value]
        return (
          <button
            key={value}
            ref={(node) => { refs.current[index] = node }}
            type="button"
            role="radio"
            aria-checked={design === value}
            aria-label={label}
            title={label}
            tabIndex={design === value || (selected < 0 && index === 0) ? 0 : -1}
            onKeyDown={(event) => onKeyDown(event, index)}
            onClick={() => onChange(value)}
            style={compact ? { minWidth: 36, minHeight: 36 } : undefined}
            className={cx("flex min-h-10 min-w-10 flex-1 items-center justify-center rounded-lg transition-colors", design === value ? "bg-surface text-accent-strong shadow-sm ring-1 ring-accent-strong" : "text-text-3 hover:text-text")}
          >
            <Icon aria-hidden className="size-3.5" />
          </button>
        )
      })}
    </div>
  )
}

function mobileThemeIsDark(theme: Theme): boolean {
  if (theme === "dark") return true
  if (theme === "light") return false
  return typeof window !== "undefined" && typeof window.matchMedia === "function" && window.matchMedia("(prefers-color-scheme: dark)").matches
}

function BrandMark() {
  return (
    <svg viewBox="0 0 32 32" aria-hidden className="mm-brand-mark size-7 shrink-0 rounded-[9px] shadow-[0_2px_6px_rgba(35,64,191,0.28)]">
      <defs>
        <linearGradient id="mm-brand-mark" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#2f52e0" />
          <stop offset="1" stopColor="#6f86ff" />
        </linearGradient>
      </defs>
      <rect width="32" height="32" rx="9" fill="url(#mm-brand-mark)" />
      <path d="M9 22V10l7 6 7-6v12" fill="none" stroke="#fff" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  )
}

function Brand() {
  return (
    <Link to="/" aria-label="Media Manager, forside" className="mm-brand inline-flex min-h-10 shrink-0 items-center gap-2.5">
      <BrandMark />
      <span className="hidden whitespace-nowrap [font-family:var(--serif)] text-[18px] leading-none tracking-[0.005em] min-[360px]:inline lg:hidden">Media <em className="italic text-accent-strong">Manager</em></span>
      <span className="mm-brand-name hidden whitespace-nowrap [font-family:var(--serif)] text-[20px] leading-none tracking-[0.005em] xl:inline">Media <em className="italic text-accent-strong">Manager</em></span>
    </Link>
  )
}

function Avatar() {
  return (
    <span aria-hidden title="Media Manager" className="mm-avatar hidden size-7 shrink-0 items-center justify-center rounded-full bg-accent-soft text-[11px] font-bold tracking-[0.02em] text-accent-strong xl:inline-flex">
      MM
    </span>
  )
}

export function AppShell({ children }: { children?: ReactNode }) {
  const counts = useCounts()
  const plex = usePlexModule()
  const navGroups = visibleGroups(plex)
  const [theme, setTheme] = useThemeChoice()
  const [design, setDesignState] = useState<Design>(readDesign)
  const setDesign = (next: Design) => {
    if (next === design) return
    setDesignState(next)
    const option = designOptions.find((entry) => entry.value === next)
    if (option) setTheme(option.defaultTheme)
  }
  useEffect(() => {
    document.documentElement.dataset.design = design
    try {
      localStorage.setItem("mm-design", design)
    } catch { /* storage blocked: the design lasts for this page only */ }
  }, [design])
  const [drawer, setDrawer] = useState(false)
  const [searching, setSearching] = useState(false)
  const drawerRef = useRef<HTMLDivElement>(null)
  const closeDrawerRef = useRef<HTMLButtonElement>(null)
  const returnFocusRef = useRef<HTMLElement | null>(null)
  const location = useLocation()

  const primary = navGroups.find((group) => !group.label)?.items ?? []
  const library = navGroups.find((group) => group.label === "Bibliotek")?.items ?? []
  const taskItems = navGroups.find((group) => group.label === "Opgaver")?.items ?? []
  const attention = taskItems.filter((item) => item.to === "/handling")
  const taskMenu = taskItems.filter((item) => item.to !== "/handling")
  const opsItems = navGroups.find((group) => group.label === "Drift")?.items ?? []
  const settings = opsItems.filter((item) => item.to === "/indstillinger")
  const opsMenu = opsItems.filter((item) => item.to !== "/indstillinger")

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

  const dark = mobileThemeIsDark(theme)
  const MobileThemeIcon = dark ? Sun : Moon
  const appearance = { theme, setTheme, design, setDesign }

  return (
    <AppearanceContext.Provider value={appearance}>
    <div className="mm-app min-h-dvh">
      <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-3 focus:top-3 focus:z-50 focus:rounded-lg focus:bg-surface focus:px-3 focus:py-2">
        Spring til indhold
      </a>
      <header className="mm-header sticky top-0 z-40 border-b border-line bg-bg/85 backdrop-blur-[14px] backdrop-saturate-[1.15]">
        <div className="mm-header-inner mx-auto flex h-[58px] max-w-[1300px] items-center gap-3 px-3.5 lg:h-16 lg:px-7">
          <Brand />
          <nav aria-label="Hovedmenu" className="mm-main-nav ml-1 hidden min-w-0 items-center gap-0 lg:flex">
            {primary.map((item) => <NavEntry key={item.to} item={item} counts={counts} variant="desktop" />)}
            {library.length > 0 ? <NavDropdown label="Bibliotek" items={library} counts={counts} /> : null}
            {taskMenu.length > 0 ? <NavDropdown label="Opgaver" items={taskMenu} counts={counts} /> : null}
            {attention.map((item) => <NavEntry key={item.to} item={item} counts={counts} variant="desktop" />)}
            {opsMenu.length > 0 ? <NavDropdown label="Drift" items={opsMenu} counts={counts} /> : null}
            {settings.map((item) => <NavEntry key={item.to} item={item} counts={counts} variant="desktop" />)}
          </nav>
          <div className="mm-header-right ml-auto hidden items-center gap-2 lg:flex">
            <div className="mm-search w-[90px] xl:w-[180px] max-xl:[&_kbd]:hidden">
              <GlobalSearch shortcut />
            </div>
            <ThemeSwitch theme={theme} onChange={setTheme} compact />
            <Avatar />
          </div>
          <div className="ml-auto flex items-center gap-1.5 lg:hidden">
            {counts.live ? (
              <Link
                to="/afspilning"
                aria-label={`${formatNumber(counts.live)} ser lige nu`}
                className="tabular inline-flex h-10 min-w-10 items-center justify-center gap-1.5 rounded-full bg-good-soft px-2.5 text-xs font-semibold text-good"
              >
                <span aria-hidden className="size-2 rounded-full bg-good animate-pulse" />
                {formatNumber(counts.live)}
              </Link>
            ) : null}
            <button
              type="button"
              onClick={() => {
                returnFocusRef.current = null // the search field takes it, not the menu button
                setSearching((value) => !value)
                setDrawer(false)
              }}
              aria-label={searching ? "Luk søgning" : "Søg i dine titler"}
              aria-expanded={searching}
              className="inline-flex size-10 items-center justify-center rounded-[10px] text-text-2 transition-colors hover:bg-surface-2 hover:text-text"
            >
              {searching ? <X aria-hidden className="size-[18px]" /> : <Search aria-hidden className="size-[18px]" />}
            </button>
            <button
              type="button"
              onClick={() => setTheme(dark ? "light" : "dark")}
              aria-label="Skift mellem lyst og mørkt tema"
              title="Skift tema"
              className="inline-flex size-10 items-center justify-center rounded-[10px] text-text-2 transition-colors hover:bg-surface-2 hover:text-text"
            >
              <MobileThemeIcon aria-hidden className="size-[18px]" />
            </button>
            <button
              type="button"
              onClick={() => { setDrawer((value) => !value); setSearching(false) }}
              aria-label={drawer ? "Luk menu" : "Åbn menu"}
              aria-expanded={drawer}
              aria-controls="mobile-menu"
              className="inline-flex size-10 items-center justify-center rounded-[10px] text-text-2 transition-colors hover:bg-surface-2 hover:text-text"
            >
              {drawer ? <X aria-hidden className="size-5" /> : <Menu aria-hidden className="size-5" />}
            </button>
          </div>
        </div>
      </header>
      {drawer ? (
        <div
          id="mobile-menu"
          ref={drawerRef}
          role="dialog"
          aria-modal="true"
          aria-label="Menu"
          className="fixed inset-x-0 bottom-0 top-[58px] z-30 overflow-y-auto bg-bg/70 p-2.5 backdrop-blur-sm sm:p-3.5 lg:hidden"
        >
          <div className="rounded-2xl border border-line bg-surface p-2 shadow-lift">
            <div className="flex items-center justify-between px-1 pt-1">
              <span className="px-2 text-[13px] font-semibold text-text-2">Menu</span>
              <button
                ref={closeDrawerRef}
                type="button"
                onClick={() => setDrawer(false)}
                aria-label="Luk menu"
                className="inline-flex size-10 items-center justify-center rounded-[10px] text-text-2 transition-colors hover:bg-surface-2 hover:text-text"
              >
                <X aria-hidden className="size-5" />
              </button>
            </div>
            <nav aria-label="Hovedmenu" className="flex flex-col">
              {navGroups.map((group, index) => (
                <div key={group.label ?? index} className={cx("flex flex-col", group.label && "mt-1 border-t border-line/70 pt-1")}>
                  {group.label ? <div className="px-3 pb-1 pt-2 text-[11px] font-semibold uppercase tracking-wider text-text-3">{group.label}</div> : null}
                  {group.items.map((item) => (
                    <NavEntry key={item.to} item={item} counts={counts} variant="menu" onNavigate={() => setDrawer(false)} />
                  ))}
                </div>
              ))}
            </nav>
            <div className="mt-1 border-t border-line/70 px-1 pb-1 pt-3">
              <div className="px-2 pb-1.5 text-[11px] font-semibold uppercase tracking-wider text-text-3">Tema</div>
              <ThemeSwitch theme={theme} onChange={setTheme} className="w-full" />
              <div className="px-2 pb-1.5 pt-3 text-[11px] font-semibold uppercase tracking-wider text-text-3">Design</div>
              <DesignSwitch design={design} onChange={setDesign} className="w-full" />
            </div>
          </div>
        </div>
      ) : null}
      {searching ? (
        <div className="sticky top-[58px] z-30 border-b border-line bg-bg/95 px-3 py-3 backdrop-blur lg:hidden">
          <GlobalSearch autoFocus onNavigate={() => setSearching(false)} />
        </div>
      ) : null}
      <main id="main" className="mm-main mx-auto w-full max-w-[1300px] px-3.5 pb-12 pt-[22px] sm:px-6 lg:px-7 lg:pb-14 lg:pt-9">
        <Suspense fallback={<div className="rounded-2xl border border-line bg-surface"><ListSkeleton rows={6} /></div>}>
          <PageBoundary resetKey={location.key}>{children ?? <Outlet />}</PageBoundary>
        </Suspense>
      </main>
    </div>
    </AppearanceContext.Provider>
  )
}
