import type { Page, Request } from "@playwright/test"

const copenhagenDayFormat = new Intl.DateTimeFormat("en-GB", { timeZone: "Europe/Copenhagen", year: "numeric", month: "2-digit", day: "2-digit" })

/** A day relative to today in Europe/Copenhagen, so calendar fixtures never fall out of the visible week. */
export function recentDay(offset: number): string {
  const parts = copenhagenDayFormat.formatToParts(new Date())
  const part = (type: string) => Number(parts.find((entry) => entry.type === type)?.value ?? 0)
  const day = new Date(Date.UTC(part("year"), part("month") - 1, part("day") + offset))
  return day.toISOString().slice(0, 10)
}

export type MockCalendarEntry = {
  media_id: string; media_kind: "movie" | "series"; media_title: string; workflow_id: string; variant: string
  season: number; episode: number; episode_title?: string; air_date?: string; monitored: boolean; workflow_state: string
  poster_url?: string; backdrop_url?: string
}

export const ids = {
  movie: "11111111-1111-4111-8111-111111111111",
  series: "22222222-2222-4222-8222-222222222222",
  attention: "33333333-3333-4333-8333-333333333333",
  season: "44444444-4444-4444-8444-444444444444",
  indexer: "55555555-5555-4555-8555-555555555555",
  seerr: "66666666-6666-4666-8666-666666666666",
  root: "77777777-7777-4777-8777-777777777777",
  profile: "88888888-8888-4888-8888-888888888888",
  plex: "99999999-9999-4999-8999-999999999999",
  recoveryJob: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
}

const now = "2026-11-03T12:00:00Z"

const attentionWorkflow = {
  id: ids.attention, media_id: ids.movie, media_kind: "movie", title: "Testfilmen", year: 2024, variant: "default", state: "needs_attention", revision: 7,
  edition: "standard", root_id: ids.root, attention_code: "altmount_job_attention", attention_detail: "AltMount reported the job failed.", owner_action_required: true,
  adopted_replacement_confirmation_required: false, created_at: now, updated_at: now, quality_profile: "Movie Danish Subs",
  available_actions: [
    { action: "reconcile_altmount", operation_id: "reconcileAltMount", method: "POST", path: `/api/v1/workflows/${ids.attention}/reconcile-altmount`, effect: "write", available: true },
    { action: "recover_altmount_submission", operation_id: "recoverAltMountSubmission", method: "POST", path: `/api/v1/workflows/${ids.attention}/recover-altmount-submission`, effect: "write", available: true },
    { action: "reverify_retained_output", operation_id: "reverifyRetainedOutput", method: "POST", path: `/api/v1/workflows/${ids.attention}/reverify-retained-output`, effect: "write", available: true, body: { job_id: ids.recoveryJob }, note: "Inspects the retained output again without contacting AltMount or fetching a new NZB." },
    { action: "reinspect_retained_movie", operation_id: "reinspectRetainedMovie", method: "POST", path: `/api/v1/workflows/${ids.attention}/reinspect-retained-movie`, effect: "write", available: true, body: { job_id: ids.recoveryJob }, note: "Inspects the retained movie output again without fetching a new NZB." },
    { action: "revive_rejected_archives", operation_id: "reviveRejectedArchives", method: "POST", path: `/api/v1/workflows/${ids.attention}/revive-rejected-archives`, effect: "write", available: true },
    { action: "relocate_links", operation_id: "relocateWorkflowLinks", method: "POST", path: `/api/v1/workflows/${ids.attention}/relocate-links`, effect: "write", available: true, note: "Only library links move; AltMount content is untouched and Plex is not refreshed." },
    { action: "search", operation_id: "searchWorkflow", method: "POST", path: `/api/v1/workflows/${ids.attention}/search`, effect: "provider", available: false, reason: "An AltMount job is active; wait for it to settle." },
    { action: "cancel", operation_id: "cancelWorkflow", method: "POST", path: `/api/v1/workflows/${ids.attention}/cancel`, effect: "write", available: true },
  ],
}

const seasonWorkflow = {
  id: ids.season, media_id: ids.series, media_kind: "series", title: "Testserien", year: 2020, variant: "season:1", state: "plex_confirmed", revision: 3,
  adopted_replacement_confirmation_required: false, created_at: now, updated_at: now, terminal_at: now, available_actions: [],
}

const media = [
  { id: ids.movie, kind: "movie", title: "Testfilmen", year: 2024, identities: [{ namespace: "tmdb", value: "1" }], metadata: { overview: "En film til tests.", tagline: "En film, der kun findes i tests.", runtime_minutes: 101, credits: [{ name: "Ida Instruktør", role: "Director", source: "tmdb" }, { name: "Anna Skuespiller", role: "Cast", character: "Hovedpersonen", source: "tmdb" }, { name: "Bo Birolle", role: "Cast", character: "Naboen", source: "tmdb" }], original_language: "da", genres: ["Drama"], sources: [{ provider: "tmdb", provider_id: "1", url: "https://www.themoviedb.org/movie/1", role: "primary" }] } },
  { id: ids.series, kind: "series", title: "Testserien", year: 2020, identities: [{ namespace: "tvdb", value: "2" }], metadata: { overview: "En serie til tests.", season_count: 1 } },
]

const routes: Array<[RegExp, (url: URL) => unknown]> = [
  [/^\/api\/v1\/dashboard$/, () => ({ counts: { movies: 1, series: 1, active_workflows: 1, needs_attention: 1, current_files: 3, recycle_entries: 0, pending_events: 2 }, recent_workflows: [attentionWorkflow, seasonWorkflow], recent_activity: [], generated_at: now })],
  [/^\/api\/v1\/overview\/weekly-summary$/, () => ({
    since: "2026-10-27T12:00:00Z", until: now,
    plays: 12, watched_seconds: 25200,
    top_titles: [{ title: "Testfilmen", kind: "movie", plays: 5 }, { title: "Testserien", kind: "series", plays: 2 }],
    failures: 3, top_failure_reason: "unknown", top_failure_count: 2,
    problem_reports: 4, self_healed: 2,
  })],
  [/^\/api\/v1\/workflows$/, (url) => (url.searchParams.get("attention") === "true" || url.searchParams.get("state") === "needs_attention" ? [attentionWorkflow] : url.searchParams.get("state") === "plex_confirmed" ? [seasonWorkflow] : [])],
  [/^\/api\/v1\/acquisition-verifications$/, () => []],
  [/^\/api\/v1\/workflows\/[0-9a-f-]+\/searches$/, () => [{ id: "run-1", mode: "targeted", state: "complete", started_at: now, completed_at: now, new_candidates: 2, indexers: [{ indexer_id: ids.indexer, indexer_name: "TestIndexer {DK}", indexer_kind: "newznab", state: "succeeded" }] }]],
  [/^\/api\/v1\/workflows\/[0-9a-f-]+\/candidates$/, () => [{ id: "cand-1", title: "Testfilmen.2024.DANiSH.1080p.WEB-DL", indexer_id: ids.indexer, indexer_name: "TestIndexer", indexer_kind: "newznab", size_bytes: 4_000_000_000, attempted: true, decision: { verdict: "eligible", score: 41000 } }]],
  [/^\/api\/v1\/workflows\/[0-9a-f-]+$/, (url) => (url.pathname.endsWith(ids.season) ? seasonWorkflow : attentionWorkflow)],
  [/^\/api\/v1\/problems$/, () => ({ problems: [], checked_at: now })],
  [/^\/api\/v1\/notices$/, () => ({ notices: [], checked_at: now })],
  [/^\/api\/v1\/errors$/, () => ({
    entries: [{ id: "job-1", area: "language", code: "subtitle_requirements_unverified", title: "Testfilmen", media_id: ids.movie, media_kind: "movie", workflow_id: ids.attention, variant: "default", subject: "Testfilmen.2024.1080p.WEB", detail: "Testfilmen.mkv has no verified da subtitle", count: 1, open: false, occurred_at: now }],
    total: 1, areas: { language: 1 }, since: now,
  })],
  [/^\/api\/v1\/system\/health$/, () => ({ database_state: "ready", database_latency_ms: 3, schema_version: 50, expected_schema: 50, outbox: { pending: 2, due: 0, retrying: 0 }, components: [{ id: ids.indexer, kind: "newznab", name: "TestIndexer", enabled: true, is_default: false, config: {}, created_at: now, updated_at: now, configuration_state: "configured", consecutive_failure: 0, last_outcome: "success" }, { id: "77777777-7777-4777-8777-777777777777", kind: "seerr", name: "Seerr - Media Manager Test med et langt navn", enabled: true, is_default: false, config: {}, created_at: now, updated_at: now, configuration_state: "configured", consecutive_failure: 0 }], mounts: [{ integration_id: "a", name: "AltMount", path: "/mnt/altmount", state: "available" }], plex_altmount: [{ plex_id: "plex-1", plex_name: "Plex i stuen", path: "/mnt/altmount", state: "missing", missing: ["media-manager"] }], plex_altmount_checked_at: now, checked_at: now })],
  [/^\/api\/v1\/system\/info$/, () => ({ version: "test", owner_only: true, browser_auth: "cosmos", api_auth: "bearer", seerr_webhook_enabled: true, metadata_providers: {}, recycle_retention_days: 30, checked_at: now })],
  [/^\/api\/v1\/system\/queue$/, () => ({ checked_at: now, due: 0, scheduled: 1, leased: 0, retrying: 0, completed_last_10m: 4, completed_last_hour: 20, by_type: [{ event_type: "workflow.search_requested", due: 0, scheduled: 1, leased: 0, retrying: 0 }] })],
  [/^\/api\/v1\/settings\/streaming$/, () => ({ playback_shield: true, saved: false, profiles: { main: { measure_on_open: true, premeasure_at: "03:45" } } })],
  [/^\/api\/v1\/settings\/stremio$/, () => ({ enabled: true, shared_links_enabled: true, version: "test", manifest_url: "https://stremio.example.test/t/manifest.json", kids_manifest_url: "https://stremio.example.test/k/manifest.json" })],
  [/^\/api\/v1\/settings\/stremio\/viewers$/, () => []],
  [/^\/api\/v1\/system\/tasks$/, () => ({ event_types: [{ event_type: "plex.scan_requested", pending: 2, due: 1, retrying: 0, completed: 40, highest_attempts: 1, latest_at: now }] })],
  [/^\/api\/v1\/files$/, () => []],
  [/^\/api\/v1\/wanted$/, () => []],
  [/^\/api\/v1\/system\/nuvio-profiles$/, () => ({ available: false })],
  [/^\/api\/v1\/system\/stale-outbox$/, () => ({ older_than_days: 30, cutoff: now, total: 0, by_type: [] })],
  [/^\/api\/v1\/system\/nuvio-collections\/(main|kids)$/, () => [{ id: "c", title: "Biblioteker", folders: [{ id: "mm-film", title: "Film", emoji: "🎬", own_cover: false, own_logo: false, rows: 2 }] }]],
  [/^\/api\/v1\/system\/catalogs\/(main|kids)\/config$/, () => ({ profile: "main", config: { libraries: [{ id: "film", name: "Film", type: "movie", rows: [{ id: "a", name: "Populære" }] }] }, follows_builtin: true, versions: [] })],
  [/^\/api\/v1\/system\/logs$/, () => [{ time: now, level: "WARN", message: "indexer slow apikey=…" }, { time: now, level: "INFO", message: "started" }]],
  [/^\/api\/v1\/system\/host$/, () => ({ at: now, cpus: 12, cpu_percent: 23, load1: 1.2, load5: 0.9, mem_total_bytes: 32e9, mem_available_bytes: 24e9, disks: [{ label: "Media Managers data", path: "/var/lib/media-manager", total_bytes: 1e12, free_bytes: 4e11 }], net_rx_bytes: 1000, net_tx_bytes: 2000, uptime_hours: 600 })],
  [/^\/api\/v1\/system\/streaming$/, () => [{ profile: "main", shield: { enabled: true, active: false, live_streams: 0 }, searches: [] }]],
  [/^\/api\/v1\/system\/streaming\/insights$/, () => ({
    indexers: [
      { integration_id: "newznab-1", name: "NZBgeek", measured: 40, danish_audio: 10, danish_subtitles: 25 },
      { integration_id: "oldboys-1", name: "OldBoys", measured: 20, danish_audio: 6, danish_subtitles: 12 },
    ],
    hints: [
      { hint: "NORDiC", measured: 12, danish_audio: 2, danish_subtitles: 9 },
      { hint: "DANiSH", measured: 8, danish_audio: 5, danish_subtitles: 7 },
      { hint: "MULTi", measured: 4, danish_audio: 1, danish_subtitles: 3 },
      { hint: "DK", measured: 6, danish_audio: 3, danish_subtitles: 2 },
      { hint: "none", measured: 30, danish_audio: 9, danish_subtitles: 18 },
    ],
    groups: [
      { name: "goodgrp", measured: 4, danish_audio: 3 },
      { name: "halfgrp", measured: 2, danish_audio: 1 },
    ],
    reliability_groups: [
      { name: "solidgrp", measured: 20, unreadable: 1, rank: 1 },
      { name: "flakygrp", measured: 5, unreadable: 8, rank: -1 },
    ],
  })],
  [/^\/api\/v1\/system\/streaming\/indexer-roi$/, () => ({
    window_days: 30,
    indexers: [
      { integration_id: "newznab-1", name: "NZBgeek", kind: "newznab", enabled: true, ambiguous_name: false, verdict: "giver_meget", searches_30d: 42, api_limit: { used: 57, limit: 1000, window_seconds: 86400, from_indexer: true }, finished_uploads_30d: 5, measured_30d: 10, danish_audio_30d: 7, missing_articles_30d: 1, start_failures_30d: 2 },
      { integration_id: "oldboys-1", name: "OldBoys", kind: "oldboys", enabled: true, ambiguous_name: false, verdict: "giver_lidt", searches_30d: 8, api_limit: { used: 2, limit: 100, window_seconds: 86400, from_indexer: false }, finished_uploads_30d: 1, measured_30d: 2, danish_audio_30d: 1, missing_articles_30d: 0, start_failures_30d: 0 },
      { integration_id: "newznab-2", name: "Stille Indexer", kind: "newznab", enabled: true, ambiguous_name: false, verdict: "bruger_kun_forespoergsler", searches_30d: 9, api_limit: { used: 4, limit: 100, window_seconds: 86400, from_indexer: false }, finished_uploads_30d: 0, measured_30d: 0, danish_audio_30d: 0, missing_articles_30d: 0, start_failures_30d: 1 },
      { integration_id: "newznab-3", name: "Ny Indexer", kind: "newznab", enabled: false, ambiguous_name: false, verdict: "ingen_data", searches_30d: 0, api_limit: { used: 0, limit: 50, window_seconds: 86400, from_indexer: false }, finished_uploads_30d: 0, measured_30d: 0, danish_audio_30d: 0, missing_articles_30d: 0, start_failures_30d: 0 },
    ],
  })],
  [/^\/api\/v1\/settings\/modules$/, () => ({ plex_library: true })],
  [/^\/api\/v1\/settings\/stremio$/, () => ({ enabled: true, shared_links_enabled: true, version: "test", manifest_url: "https://stremio.example.test/t/manifest.json", kids_manifest_url: "https://stremio.example.test/k/manifest.json" })],
  [/^\/api\/v1\/settings\/stremio\/viewers$/, () => []],
  [/^\/api\/v1\/system\/catalogs$/, () => [{ profile: "kids", mdblist: false, outcome: "held", running: false, last_attempt: now, snapshot_at: now, next_night: now, log: ["uændret"], shrunk: { films: "40 → 1" }, rows: [{ id: "films", name: "Ugens film", library: "Børnefilm", title_count: 1, titles: [] }] }]],
  [/^\/api\/v1\/system\/catalogs\/kids\/rows\/films$/, () => ({ id: "films", name: "Ugens film", library: "Børnefilm", title_count: 1, titles: [{ name: "Prøvefilmen", year: "2025", poster: "" }] })],
  [/^\/api\/v1\/system\/playback$/, () => ({ live: [], history: [], shield: { enabled: true, active: false, live_streams: 0 }, sharing_alerts: [] })],
  [/^\/api\/v1\/calendar$/, () => [{ media_id: ids.series, media_kind: "series", media_title: "Testserien", workflow_id: ids.season, variant: "season:2:episode:1", season: 2, episode: 1, episode_title: "Pilot", air_date: recentDay(-2), monitored: true, workflow_state: "waiting" }]],
  [/^\/api\/v1\/media$/, (url) => {
    const tmdbIDs = url.searchParams.get("tmdb_ids")?.split(",").map((id) => id.trim()).filter(Boolean)
    if (tmdbIDs && tmdbIDs.length > 0) {
      const wanted = new Set(tmdbIDs)
      return media.filter((item) => item.identities.some((identity) => identity.namespace === "tmdb" && wanted.has(identity.value)))
    }
    const imdbIDs = url.searchParams.get("imdb_ids")?.split(",").map((id) => id.trim().toLowerCase()).filter(Boolean)
    if (imdbIDs && imdbIDs.length > 0) {
      const wanted = new Set(imdbIDs)
      return media.filter((item) => item.identities.some((identity) => identity.namespace === "imdb" && wanted.has(identity.value.toLowerCase())))
    }
    const q = url.searchParams.get("q")?.trim().toLowerCase()
    if (q !== undefined && q !== "") {
      if (q.length < 2) return []
      const limit = Math.max(1, Math.min(50, Number(url.searchParams.get("limit")) || 6))
      const kind = url.searchParams.get("kind")
      return media
        .filter((item) => !kind || item.kind === kind)
        .filter((item) => item.title.toLowerCase().includes(q) || String(item.year ?? "") === q)
        .slice(0, limit)
    }
    return url.searchParams.get("offset") === "0" || !url.searchParams.get("offset") ? media : []
  }],
  [/^\/api\/v1\/library$/, (url) => {
    // Mirrors the server's paged library read: search, kind, status, folder,
    // sort, counts and the per-title status the poster badge shows.
    const statuses: Record<string, { media_id: string; in_plex: boolean; missing: number; attention: boolean; root_ids: string[]; added_at?: string }> = {
      [ids.movie]: { media_id: ids.movie, in_plex: true, missing: 0, attention: true, root_ids: [ids.root], added_at: "2026-11-01T10:00:00Z" },
      [ids.series]: { media_id: ids.series, in_plex: true, missing: 0, attention: false, root_ids: [], added_at: "2026-11-02T10:00:00Z" },
    }
    const q = (url.searchParams.get("q") ?? "").trim().toLowerCase()
    const kind = url.searchParams.get("kind") ?? ""
    const statusFilter = url.searchParams.get("status") ?? ""
    const folder = url.searchParams.get("folder") ?? ""
    const sort = url.searchParams.get("sort") ?? "title"
    const limit = Math.min(200, Math.max(1, Number(url.searchParams.get("limit")) || 100))
    const offset = Math.max(0, Number(url.searchParams.get("offset")) || 0)
    const matchesStatus = (entry: { in_plex: boolean; missing: number; attention: boolean }) =>
      statusFilter === "missing" ? entry.missing > 0
        : statusFilter === "attention" ? entry.attention
          : statusFilter === "not_fetched" ? !entry.in_plex && entry.missing === 0
            : true
    const kindItems = media.filter((item) => !kind || item.kind === kind)
    const kindStatuses = kindItems.map((item) => statuses[item.id]).filter(Boolean)
    const folderCounts = new Map<string, number>()
    for (const entry of kindStatuses) for (const root of entry.root_ids ?? []) folderCounts.set(root, (folderCounts.get(root) ?? 0) + 1)
    const filtered = kindItems.filter((item) => {
      const entry = statuses[item.id]
      const metadata = (item.metadata ?? {}) as { original_title?: string; aliases?: Array<{ name?: string }> }
      const names = [item.title, metadata.original_title ?? "", ...(metadata.aliases ?? []).map((alias) => alias.name ?? "")].join(" ").toLowerCase()
      if (q && !names.includes(q) && String(item.year ?? "") !== q) return false
      if (statusFilter && (!entry || !matchesStatus(entry))) return false
      if (folder && !(entry?.root_ids ?? []).includes(folder)) return false
      return true
    })
    const sorted = [...filtered].sort((a, b) => {
      if (sort === "added") {
        const aAt = statuses[a.id]?.added_at ?? ""
        const bAt = statuses[b.id]?.added_at ?? ""
        if (aAt !== bAt) return aAt < bAt ? 1 : -1
      }
      if (sort === "year_desc" && (a.year ?? 0) !== (b.year ?? 0)) return (b.year ?? 0) - (a.year ?? 0)
      if (sort === "year_asc" && (a.year ?? 9999) !== (b.year ?? 9999)) return (a.year ?? 9999) - (b.year ?? 9999)
      return a.title.localeCompare(b.title, "da")
    })
    return {
      items: sorted.slice(offset, offset + limit).map((item) => ({ ...item, status: statuses[item.id] })),
      total: sorted.length, limit, offset,
      kind_counts: { all: media.length, movies: media.filter((item) => item.kind === "movie").length, series: media.filter((item) => item.kind === "series").length },
      status_counts: {
        all: kindItems.length,
        missing: kindStatuses.filter((entry) => entry.missing > 0).length,
        attention: kindStatuses.filter((entry) => entry.attention).length,
        not_fetched: kindStatuses.filter((entry) => !entry.in_plex && entry.missing === 0).length,
      },
      folders: [...folderCounts.entries()].map(([root_id, count]) => ({ root_id, count })),
      unknown: 0,
    }
  }],
  [/^\/api\/v1\/media\/gaps$/, () => ({
    series: [
      { media_id: ids.series, title: "Testserien", year: 2020, tmdb_id: "500", root_id: ids.root, season_count: 5, status: "Returning Series", known_seasons: [2, 3], new_seasons: [4, 5], older_seasons: [1], stopped_seasons: [1], metadata_at: now },
    ],
    movies: [{ media_id: ids.movie, title: "Testfilmen", year: 2024, root_id: ids.root, last_state: "cancelled", last_at: now }],
  })],
  [/^\/api\/v1\/media\/status$/, () => [{ media_id: ids.movie, in_plex: false, missing: 1, attention: true, root_ids: [] }, { media_id: ids.series, in_plex: true, missing: 0, attention: false, root_ids: [ids.root], added_at: now }]],
  [/^\/api\/v1\/media\/recent$/, () => [{ media_id: ids.series, media_kind: "series", title: "Testserien", year: 2020, variant: "season:1:episode:2", edition: "", added_at: now }]],
  [/^\/api\/v1\/media\/[0-9a-f-]+\/detail$/, (url) => {
    const item = url.pathname.includes(ids.series) ? media[1] : media[0]
    return item.kind === "series"
      ? { media: item, workflows: [seasonWorkflow], seasons: [{ number: 1, monitored: true, prefer_season_pack: true, search_immediately: true, state: "plex_confirmed", expected_episodes: 2, updated_at: now, episodes: [{ number: 1, title: "Et" }, { number: 2, title: "To" }] }], files: [] }
      : { media: item, workflows: [attentionWorkflow], seasons: [], files: [] }
  }],
  [/^\/api\/v1\/requests$/, (url) => (url.searchParams.get("offset") === "0" ? [
    { id: "req-1", request_id: "41", seerr_instance_id: ids.seerr, media_kind: "movie", title: "Ønskefilmen", year: 2025, requester: "Mor", requested_at: now, updated_at: now, seerr_state: "1", lifecycle: "not_approved", workflow_count: 0, confirmed_count: 0, attention_count: 0, season_count: 0, available_seasons: 0 },
    { id: "req-2", request_id: "42", seerr_instance_id: ids.seerr, media_kind: "movie", title: "Testfilmen", year: 2024, media_id: ids.movie, updated_at: now, seerr_state: "2", lifecycle: "waiting", waiting_reason: "no eligible release yet", workflow_count: 1, confirmed_count: 0, attention_count: 0, season_count: 0, available_seasons: 0 },
  ] : [])],
  [/^\/api\/v1\/indexers$/, () => [{ id: ids.indexer, name: "TestIndexer {DK}", kind: "newznab", enabled: true, commissioned: true, budget: { query_limit: 1000, grab_limit: 100, background_query_limit: 200, minimum_interval_ms: 2000, page_limit: 100, window_seconds: 86400, source: "owner_stated" }, downloads_30d: { finished: 8, verified: 6 }, new_uploads: { last_read_at: now, next_read_at: now, last_outcome: "ok", matches_24h: 3 }, usage: { queries_used: 400, queries_remaining: 600, background_queries_remaining: 50, grabs_used: 3, grabs_remaining: 97 }, pacing: { consecutive_failures: 0, last_outcome: "success", last_outcome_at: now }, search_outcomes_24h: [{ state: "succeeded", count: 380 }, { state: "deferred", count: 20 }] }]],
  [/^\/api\/v1\/settings\/oldboys\/credentials$/, () => ({ available: true, configured: true, enabled: true, updated_at: now })],
  [/^\/api\/v1\/settings\/quality-profiles$/, () => [{ id: ids.profile, media_kind: "movie", name: "Movie Danish Subs", policy_version: 1, policy: { rules: [], required_subtitle_languages: ["da"] }, upgrades_enabled: true, is_default: true, enabled: true }]],
  [/^\/api\/v1\/settings\/library-roots$/, () => [
    { id: ids.root, media_kind: "movie", name: "Film", destination_root: "/media/Movies", plex_visible_root: "/media/Movies", source_visible_root: "/mnt/altmount", is_default: true, enabled: true },
    { id: "root-kids", media_kind: "movie", name: "Børnefilm", destination_root: "/media/Kids", plex_visible_root: "/media/Kids", source_visible_root: "/mnt/altmount", is_default: false, enabled: true },
    { id: "root-4k", media_kind: "movie", name: "Film 4K", destination_root: "/media/Film 4K", plex_visible_root: "/media/Film 4K", source_visible_root: "/mnt/altmount", edition: "4k", is_default: false, enabled: true },
  ]],
  [/^\/api\/v1\/settings\/integrations$/, () => [
    { id: ids.seerr, kind: "seerr", name: "Seerr", enabled: true, is_default: true, config: {}, created_at: now, updated_at: now },
    { id: ids.plex, kind: "plex", name: "Plex", enabled: true, is_default: true, config: { base_url: "http://plex:32400", allow_http: true }, secret_ref: `sealed:integration:${ids.plex}`, created_at: now, updated_at: now },
  ]],
  [/^\/api\/v1\/settings\/integrations\/[0-9a-f-]+\/plex-libraries$/, () => [
    { key: "7", title: "Film 4K", type: "movie", locations: ["/media/Film 4K"] },
    { key: "8", title: "Serier", type: "show", locations: ["/media/Serier"] },
  ]],
  [/^\/api\/v1\/setup\/status$/, () => ({
    complete: false, secret_storage_enabled: true, servarr_enabled: false, seerr_intake_enabled: true,
    steps: [
      { id: "plex", done: true, optional: false, detail: "Plex" }, { id: "altmount", done: false, optional: false, detail: "Add AltMount" },
      { id: "usenet", done: true, optional: false, detail: "1 news servers" },
      { id: "indexer", done: true, optional: false, detail: "1 commissioned" }, { id: "movie_root", done: true, optional: false, detail: "Film" },
      { id: "series_root", done: false, optional: false, detail: "Add a library folder and make it the default" }, { id: "movie_profile", done: true, optional: false, detail: "Movie Danish Subs" },
      { id: "series_profile", done: false, optional: false, detail: "Choose a default quality profile" }, { id: "metadata", done: false, optional: true, detail: "Set TMDB_ACCESS_TOKEN" },
      { id: "seerr", done: true, optional: true, detail: "Seerr" },
    ],
  })],
  [/^\/api\/v1\/settings\/integrations\/[0-9a-f-]+\/seerr-routes$/, () => ({ routes: [{ id: "route-1", seerr_instance_id: ids.seerr, media_kind: "movie", root_folder: "/media/Movies", library_root_id: ids.root, enabled: true, created_at: now, updated_at: now }], observed_folders: [] })],
  [/^\/api\/v1\/settings\/notifications$/, () => []],
  [/^\/api\/v1\/notifications\/deliveries$/, () => []],
  [/^\/api\/v1\/blocklist$/, () => []],
  [/^\/api\/v1\/intelligence\/releases$/, () => [{ id: "cand-observed", workflow_id: ids.attention, media_id: ids.movie, media_kind: "movie", media_title: "Testfilmen", media_year: 2024, variant: "default", title: "Testfilmen.2024.DANiSH.1080p.WEB-DL", indexer_id: ids.indexer, indexer_name: "TestIndexer {DK}", size_bytes: 4_000_000_000, verdict: "eligible", selected: false, reasons: [], normalized_facts: [], problems: [], observed_at: now, last_observed_at: now }]],
  [/^\/api\/v1\/system\/altmount$/, () => ({ altmount: { id: "altmount-1", name: "AltMount" }, version: "v0.4.0", build: "standard", can_switch: true, drive: { status: "running", healthy: true, path: "/mnt/altmount" }, download_speed_bytes_per_sec: 12_500_000, bytes_downloaded_24h: 412_000_000_000, unavailable: [], checked_at: now, servers: [
    { id: "provider_1", name: "Hovedserver med et meget langt navn til mobil", host: "news.example-provider-with-a-long-hostname.test", enabled: true, is_backup_provider: false, quota_set: true, live: { id: "provider_1", host: "news.example.test", state: "active", used_connections: 21, max_connections: 50, error_count: 12, failure_reason: "", current_speed_bytes_per_sec: 9_000_000, ping_ms: 13, missing_warning: false, byte_count_24h: 322_000_000_000, quota_bytes: 1_000_000_000_000, quota_used: 820_000_000_000, quota_reset_at: "2026-12-01T00:00:00Z", quota_exceeded: false } },
    { id: "provider_2", host: "backup.example.test", enabled: true, is_backup_provider: true, quota_set: false, live: { id: "provider_2", host: "backup.example.test", state: "active", used_connections: 0, max_connections: 10, error_count: 0, failure_reason: "", current_speed_bytes_per_sec: 0, ping_ms: 20, missing_warning: true, byte_count_24h: 0, quota_bytes: 0, quota_used: 0, quota_exceeded: false } },
    { id: "provider_3", host: "old.example.test", enabled: false, is_backup_provider: false, quota_set: false },
  ], streams: [
    { file: "Far.Skal.Giftes.1941.DANiSH.1080p.WEB.H264-EGEN.mkv", title: { media_id: ids.movie, kind: "movie", title: "Far skal giftes", year: 1941 }, source: "FUSE", status: "Streaming", started_at: now, last_activity: now, total_size: 2_793_771_338, current_offset: 1_389_625_344, bytes_per_second: 720_875 },
    { file: "Other.File.2020.mkv", source: "WebDAV", status: "Buffering", started_at: now, last_activity: now, total_size: 1_000_000_000, current_offset: 0, bytes_per_second: 0 },
  ] })],
  [/^\/api\/v1\/settings\/usenet-servers$/, () => ({ altmount: { id: "altmount-1", name: "AltMount" }, servers: [
    { id: "provider_1", name: "Hovedudbyder", host: "news.example.test", port: 563, username: "me", max_connections: 20, tls: true, insecure_tls: false, password_set: true, enabled: true, is_backup_provider: false, last_rtt_ms: 41, quota_bytes: 0, quota_period_hours: 0 },
    { id: "provider_2", host: "backup.example.test", port: 563, username: "me2", max_connections: 5, tls: true, insecure_tls: false, password_set: true, enabled: false, is_backup_provider: true, last_rtt_ms: 0, quota_bytes: 0, quota_period_hours: 0 },
  ] })],
  [/^\/api\/v1\/setup\/plex\/login\/login1$/, () => ({ state: "approved", servers: [{ id: "machine-1", name: "Hjemme", owned: true, recommended: "http://plex:32400", addresses: [{ uri: "http://plex:32400", local: true, relay: false, reachable: true }, { uri: "https://10-0-0-5.abc.plex.direct:32400", local: true, relay: false, reachable: true }] }] })],
  [/^\/api\/v1\/backups$/, () => ({ configured: true, format: "mmbackup", restore_verification: "isolated", automatic_deletion: false, production_restore: false, offsite: { configured: false, kind: "", prefix: "" }, records: [{ id: "b1", state: "verified", format: "mmbackup", filename: "media-manager-test.mmbackup", size_bytes: 1_000_000, attempts: 1, created_at: now, completed_at: now }] })],
  [/^\/api\/v1\/recycle$/, () => []],
  [/^\/api\/v1\/repairs$/, () => []],
  [/^\/api\/v1\/collections$/, () => []],
  [/^\/api\/v1\/adoption$/, () => []],
  [/^\/api\/v1\/activity$/, () => [{ id: "act-1", kind: "audit", actor: "owner", action: "workflow.search_requested", aggregate_type: "workflow", aggregate_id: ids.attention, detail: {}, occurred_at: now }]],
  [/^\/api\/v1\/import-lists$/, () => [{
    id: "44444444-4444-4444-8444-444444444444", name: "Danske favoritter", provider: "mdblist", enabled: true,
    source_owner: "someone", source_slug: "danske-favoritter", source_url: "https://mdblist.com/lists/someone/danske-favoritter",
    series_root_id: "r2", series_root_name: "Serier", last_synced_at: now, next_sync_at: now, last_sync_state: "ok",
    entries: { total: 3, pending: 0, added: 1, in_library: 1, removed_earlier: 0, failed: 1 }, created_at: now, updated_at: now,
  }]],
  [/^\/api\/v1\/import-lists\/[^/]+\/entries$/, () => [
    { media_kind: "movie", tmdb_id: 1, title: "Testfilmen", year: 2024, rank: 1, state: "in_library", media_id: ids.movie, attempts: 0, first_seen_at: now, last_seen_at: now, updated_at: now },
    { media_kind: "series", tmdb_id: 2, title: "Testserien", year: 2023, rank: 2, state: "added", media_id: ids.series, attempts: 0, first_seen_at: now, last_seen_at: now, updated_at: now },
    { media_kind: "series", tmdb_id: 3, title: "Kommer snart", rank: 3, state: "failed", detail: "no_episodes", attempts: 2, first_seen_at: now, last_seen_at: now, updated_at: now },
  ]],
  [/^\/api\/v1\/discovery\/search$/, () => ({ page: 1, totalPages: 1, totalResults: 1, results: [{ id: 99, mediaType: "movie", title: "Nyfilmen", releaseDate: "2025-05-01" }] })],
  [/^\/api\/v1\/discovery\/movie\/99$/, () => ({ kind: "movie", title: "Nyfilmen", year: 2025, tmdb_id: 99, identities: [{ namespace: "tmdb", value: "99", source: "seerr_metadata" }], metadata: { overview: "En ny film." }, enrichment_state: "tmdb_via_seerr", provider_states: {} })],
  [/^\/api\/v1\/sources$/, () => []],
  [/^\/api\/v1\/collections$/, () => []],
  [/^\/api\/v1\/recycle$/, () => []],
  [/^\/api\/v1\/adoption$/, () => []],
  [/^\/api\/v1\/acquisition-verifications$/, () => []],
  [/^\/api\/v1\/settings\/quality-profile-presets$/, () => []],
  [/^\/api\/v1\/settings\/stremio$/, () => ({ enabled: true, shared_links_enabled: false, version: "test", manifest_url: "http://127.0.0.1:4174/stremio/manifest.json", configure_url: "http://127.0.0.1:4174/stremio/configure" })],
  [/^\/api\/v1\/settings\/stremio\/viewers$/, () => []],
  [/^\/api\/v1\/settings\/integrations\/[0-9a-f-]+\/seerr-webhook$/, () => ({ intake_running: true, webhook: { webhook_url: "http://127.0.0.1:4174/api/v1/seerr/webhook", enabled: true, managed: false }, suggested_url: "http://127.0.0.1:4174/api/v1/seerr/webhook" })],
  [/^\/api\/v1\/import-lists\/[^/]+$/, () => ({
    id: "44444444-4444-4444-8444-444444444444", name: "Danske favoritter", provider: "mdblist", enabled: true,
    source_owner: "someone", source_slug: "danske-favoritter", source_url: "https://mdblist.com/lists/someone/danske-favoritter",
    series_root_id: "r2", series_root_name: "Serier", last_synced_at: now, next_sync_at: now, last_sync_state: "ok",
    entries: { total: 3, pending: 0, added: 1, in_library: 1, removed_earlier: 0, failed: 1 }, created_at: now, updated_at: now,
  })],
]

export type Recorded = { method: string; path: string; body: unknown }

export type MockSupportAction = { id: string; kind: string; status: string; release?: string; release_key?: string; scope_key?: string; scope_kind?: string; scope_imdb?: string; scope_title?: string; detail?: string; undo_key?: string; created_at: string; undone_at?: string }
export type MockSupportTicket = { id: string; viewer: string; profile: string; title: string; imdb?: string; kind?: string; season?: number; episode?: number; category: string; message: string; telemetry: Record<string, unknown>; actions?: MockSupportAction[]; status: "open" | "resolved"; reply: string; created_at: string; resolved_at?: string }
export type MockReleaseBan = { key: string; release: string; reason: string; created_at: string; scope?: Record<string, unknown> }
export type MockStremioViewer = { name: string; profile: "main" | "teen" | "kids"; manifest_url: string; portal_url?: string; created_at: string; expires_at?: string; device?: string; dolby_vision?: "yes" | "no" | ""; language?: string; max_concurrent_streams?: number; needs_new_address?: boolean }

const fixtureTitles = new Set(["Testfilmen", "Testserien", "Far skal giftes"])

/** Replaces the long mock media titles with a short, year-less title. */
function withShortTitles(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(withShortTitles)
  if (!value || typeof value !== "object") return value
  const copy: Record<string, unknown> = {}
  for (const [key, child] of Object.entries(value)) copy[key] = withShortTitles(child)
  if (typeof copy.title === "string" && fixtureTitles.has(copy.title)) {
    copy.title = "Up"
    delete copy.year
  }
  if (typeof copy.media_title === "string" && fixtureTitles.has(copy.media_title)) {
    copy.media_title = "Up"
    delete copy.media_year
  }
  return copy
}

/** Serves the mock API and records every write the page sends. */
export async function mockApi(page: Page, options: { shortTitles?: boolean; supportTickets?: MockSupportTicket[]; releaseBans?: MockReleaseBan[]; stremioViewers?: MockStremioViewer[]; calendar?: MockCalendarEntry[] } = {}): Promise<Recorded[]> {
  const writes: Recorded[] = []
  const supportTickets = (options.supportTickets ?? []).map((ticket) => ({ ...ticket, actions: ticket.actions?.map((action) => ({ ...action })) }))
  let releaseBans = (options.releaseBans ?? []).map((ban) => ({ ...ban }))
  const stremioViewers = (options.stremioViewers ?? []).map((viewer) => ({ ...viewer }))
  const backgroundLanes = [
    { id: "premeasure", pausable: true, paused: false },
    { id: "explore", pausable: true, paused: false },
    { id: "catalog_refresh", pausable: true, paused: false },
    { id: "backup", pausable: false, paused: false },
    { id: "notification", pausable: false, paused: false },
    { id: "cleanup", pausable: false, paused: false },
  ]
  await page.route("**/api/**", async (route) => {
    const request: Request = route.request()
    const url = new URL(request.url())
    if (request.method() === "POST" && url.pathname === "/api/v1/media/title-matches") {
      const body = (request.postData() ? JSON.parse(request.postData()!) : {}) as { kind?: string; guesses?: Array<{ title: string; year?: number }> }
      const fold = (value: string) => value.toLowerCase().normalize("NFKD").replace(/[\u0300-\u036f]/g, "").replace(/[^a-z0-9æøå]+/g, " ").trim()
      const matches = (body.guesses ?? []).map((guess) => {
        const candidates = media.filter((item) => (!body.kind || item.kind === body.kind) && fold(item.title) === fold(guess.title))
        const found = guess.year ? candidates.find((item) => item.year === guess.year) : candidates.length === 1 ? candidates[0] : undefined
        return { title: guess.title, ...(guess.year ? { year: guess.year } : {}), ...(found ? { media: { id: found.id, kind: found.kind, title: found.title, year: found.year } } : {}) }
      })
      return route.fulfill({ json: { data: matches } })
    }
    if (request.method() === "GET" && url.pathname === "/api/v1/support/tickets") {
      const status = url.searchParams.get("status") ?? ""
      const data = supportTickets.filter((ticket) => !status || ticket.status === status)
      return route.fulfill({ json: { data: options.shortTitles ? withShortTitles(data) : data } })
    }
    if (request.method() === "GET" && url.pathname === "/api/v1/streaming/release-bans") {
      return route.fulfill({ json: { data: options.shortTitles ? withShortTitles(releaseBans) : releaseBans } })
    }
    if (request.method() === "GET" && url.pathname === "/api/v1/settings/stremio/viewers") {
      return route.fulfill({ json: { data: stremioViewers } })
    }
    if (request.method() === "GET" && url.pathname === "/api/v1/system/lanes") {
      return route.fulfill({ json: { data: backgroundLanes } })
    }
    if (request.method() !== "GET") {
      const body = request.postData() ? JSON.parse(request.postData()!) : null
      writes.push({ method: request.method(), path: url.pathname, body })
      const backgroundLane = url.pathname.match(/^\/api\/v1\/system\/lanes\/([^/]+)$/)
      if (backgroundLane && request.method() === "PATCH") {
        const lane = backgroundLanes.find((item) => item.id === decodeURIComponent(backgroundLane[1] ?? ""))
        if (!lane) return route.fulfill({ status: 404, json: { error: { code: "not_found", message: "unknown background lane" } } })
        if (!lane.pausable) return route.fulfill({ status: 409, json: { error: { code: "lane_protected", message: "backup, notification and cleanup lanes can never be paused" } } })
        lane.paused = Boolean((body as { paused?: boolean } | null)?.paused)
        return route.fulfill({ json: { data: lane } })
      }
      if (url.pathname === "/api/v1/system/stale-outbox/retire" && request.method() === "POST") {
        const payload = (body ?? {}) as { older_than_days?: number; confirm?: boolean }
        if (!payload.confirm) return route.fulfill({ status: 400, json: { error: { code: "confirmation_required", message: "send confirm=true" } } })
        return route.fulfill({ json: { data: { retired: 0, older_than_days: payload.older_than_days ?? 30, cutoff: now } } })
      }
      if (url.pathname === "/api/v1/system/streaming/premeasure" && request.method() === "POST") {
        const payload = (body ?? {}) as { imdb?: string; kind?: "movie" | "series"; season?: number; episode?: number }
        return route.fulfill({ json: { data: {
          imdb: payload.imdb ?? "", kind: payload.kind ?? "movie", season: payload.season, episode: payload.episode,
          outcome: "covered", reason: "Udgaven er klargjort nu.",
        } } })
      }
      if (url.pathname === "/api/v1/system/streaming/premeasure/tonight" && request.method() === "POST") {
        return route.fulfill({ json: { data: { status: "queued", queued: 2 } } })
      }
      if (url.pathname === "/api/v1/settings/stremio/viewers" && request.method() === "POST") {
        const payload = (body ?? {}) as { name?: string; profile?: MockStremioViewer["profile"]; expires_in_hours?: number }
        const name = (payload.name ?? "").trim()
        if (!name) return route.fulfill({ status: 400, json: { error: { code: "invalid_viewer", message: "a viewer needs a name" } } })
        if (stremioViewers.some((viewer) => viewer.name === name)) return route.fulfill({ status: 409, json: { error: { code: "viewer_exists", message: "a viewer with that name already exists" } } })
        const hours = Number(payload.expires_in_hours ?? 0)
        const viewer: MockStremioViewer = {
          name,
          profile: payload.profile ?? "main",
          manifest_url: `https://stremio.example.test/${encodeURIComponent(name)}/manifest.json`,
          portal_url: `https://stremio.example.test/${encodeURIComponent(name)}/min-side`,
          created_at: new Date().toISOString(),
          ...(hours ? { expires_at: new Date(Date.now() + hours * 3_600_000).toISOString() } : {}),
        }
        stremioViewers.push(viewer)
        return route.fulfill({ status: 201, json: { data: viewer } })
      }
      const viewerItem = url.pathname.match(/^\/api\/v1\/settings\/stremio\/viewers\/([^/]+)$/)
      if (viewerItem && request.method() === "PATCH") {
        const name = decodeURIComponent(viewerItem[1] ?? "")
        const viewer = stremioViewers.find((item) => item.name === name)
        if (!viewer) return route.fulfill({ status: 404, json: { error: { code: "not_found", message: "no viewer with that name" } } })
        const payload = (body ?? {}) as Record<string, unknown>
        if (typeof payload.name === "string" && payload.name.trim()) viewer.name = payload.name.trim()
        if (payload.profile === "teen" || payload.profile === "kids") viewer.profile = payload.profile
        if ("expires_in_hours" in payload) {
          const hours = Number(payload.expires_in_hours)
          if (hours > 0) viewer.expires_at = new Date(Date.now() + hours * 3_600_000).toISOString()
          else delete viewer.expires_at
        }
        if ("max_concurrent_streams" in payload) {
          const limit = Number(payload.max_concurrent_streams)
          if (limit > 0) viewer.max_concurrent_streams = limit
          else delete viewer.max_concurrent_streams
        }
        if ("device" in payload) {
          if (payload.device) viewer.device = String(payload.device)
          else delete viewer.device
        }
        if ("dolby_vision" in payload) {
          if (payload.dolby_vision) viewer.dolby_vision = payload.dolby_vision as MockStremioViewer["dolby_vision"]
          else delete viewer.dolby_vision
        }
        if ("language" in payload) {
          if (payload.language) viewer.language = String(payload.language)
          else delete viewer.language
        }
        return route.fulfill({ json: { data: viewer } })
      }
      if (viewerItem && request.method() === "DELETE") {
        const name = decodeURIComponent(viewerItem[1] ?? "")
        const index = stremioViewers.findIndex((item) => item.name === name)
        if (index < 0) return route.fulfill({ status: 404, json: { error: { code: "not_found", message: "no viewer with that name" } } })
        stremioViewers.splice(index, 1)
        return route.fulfill({ status: 204 })
      }
      const viewerRotate = url.pathname.match(/^\/api\/v1\/settings\/stremio\/viewers\/([^/]+)\/rotate$/)
      if (viewerRotate && request.method() === "POST") {
        const name = decodeURIComponent(viewerRotate[1] ?? "")
        const viewer = stremioViewers.find((item) => item.name === name) ?? { name, profile: "main" as const, manifest_url: "", created_at: now }
        viewer.manifest_url = "https://stremio.example.test/new/manifest.json"
        viewer.portal_url = "https://stremio.example.test/new/min-side"
        viewer.needs_new_address = false
        return route.fulfill({ json: { data: viewer } })
      }
      const resolveTicket = url.pathname.match(/^\/api\/v1\/support\/tickets\/([^/]+)\/resolve$/)
      if (request.method() === "POST" && resolveTicket) {
        const ticket = supportTickets.find((item) => item.id === decodeURIComponent(resolveTicket[1] ?? ""))
        if (!ticket) return route.fulfill({ status: 404, json: { error: { code: "not_found", message: "ticket not found" } } })
        ticket.status = "resolved"
        ticket.reply = typeof (body as { reply?: unknown } | null)?.reply === "string" ? (body as { reply: string }).reply : ""
        return route.fulfill({ json: { data: ticket } })
      }
      const undoAction = url.pathname.match(/^\/api\/v1\/support\/tickets\/([^/]+)\/actions\/([^/]+)\/undo$/)
      if (request.method() === "POST" && undoAction) {
        const ticket = supportTickets.find((item) => item.id === decodeURIComponent(undoAction[1] ?? ""))
        const action = ticket?.actions?.find((item) => item.id === decodeURIComponent(undoAction[2] ?? ""))
        if (!ticket || !action) return route.fulfill({ status: 404, json: { error: { code: "not_found", message: "ticket action not found" } } })
        action.status = "undone"
        return route.fulfill({ json: { data: ticket } })
      }
      if (request.method() === "POST" && url.pathname === "/api/v1/streaming/release-bans") {
        const payload = (body ?? {}) as { release?: string; reason?: string }
        const release = payload.release ?? ""
        const ban = { key: release.toLowerCase().replace(/[^a-z0-9]+/g, ""), release, reason: payload.reason ?? "", created_at: now }
        releaseBans = [ban, ...releaseBans.filter((item) => item.key !== ban.key)]
        return route.fulfill({ status: 201, json: { data: ban } })
      }
      const removeBan = url.pathname.match(/^\/api\/v1\/streaming\/release-bans\/([^/]+)$/)
      if (request.method() === "DELETE" && removeBan) {
        const key = decodeURIComponent(removeBan[1] ?? "")
        releaseBans = releaseBans.filter((item) => item.key !== key)
        return route.fulfill({ status: 204 })
      }
      if (url.pathname === "/api/v1/settings/usenet-servers/test") return route.fulfill({ json: { data: { ok: true, rtt_ms: 23 } } })
      if (/^\/api\/v1\/system\/catalogs\/(main|kids)\/lint$/.test(url.pathname)) return route.fulfill({ json: { data: { lint: { errors: [], warnings: [], rows: 0 } } } })
      if (/^\/api\/v1\/system\/catalogs\/(main|kids)\/preview$/.test(url.pathname)) {
        const payload = (body ?? {}) as { row_id?: string }
        return route.fulfill({ json: { data: { id: payload.row_id ?? "", name: "Populære", title_count: 2, titles: [{ name: "Testfilmen", poster: "https://poster.example/1.jpg", year: "2024" }, { name: "Testserien", poster: "https://poster.example/2.jpg", year: "2020" }] } } })
      }
      if (url.pathname.endsWith("/check")) return route.fulfill({ json: { data: { ok: true, detail: "Plex answered and shows 2 libraries" } } })
      if (url.pathname === "/api/v1/setup/plex/login") return route.fulfill({ status: 201, json: { data: { id: "login1", auth_url: "https://app.plex.tv/auth#?code=abc", expires_at: now } } })
      if (url.pathname === "/api/v1/setup/plex/login/login1/connect") return route.fulfill({ json: { data: { integration: { id: ids.plex, kind: "plex", name: "Hjemme", enabled: true, is_default: true, config: { base_url: "http://plex:32400" }, created_at: now, updated_at: now }, created: true, check: { ok: true, detail: "Plex answered and shows 2 libraries" } } } })
      if (url.pathname === "/api/v1/setup/plex-access") {
        const apply = Boolean((JSON.parse(request.postData() ?? "{}") as { apply?: boolean }).apply)
        const changes = [
          { kind: "add_folder", purpose: "altmount", path: "/mnt/altmount" },
          { kind: "add_library_path", purpose: "movies", path: "/libraries/movies", library: "Film" },
        ]
        return route.fulfill({ json: { data: { plex_container: "plex", changes, plex_paths: { altmount: "/mnt/altmount" }, restart: true, applied: apply } } })
      }
      if (url.pathname === "/api/v1/system/altmount/switch") {
        const apply = Boolean((JSON.parse(request.postData() ?? "{}") as { apply?: boolean }).apply)
        return route.fulfill({ json: { data: { container: "altmount", current_image: "ghcr.io/kipsilabs/altmount:latest", current_version: "v0.4.0", new_image: "ghcr.io/media-manager52/altmount:mm-stable", base_version: "0.4.0", already_media_manager: false, applied: apply, new_version: apply ? "v0.4.0-mm.3" : undefined } } })
      }
      if (url.pathname === "/api/v1/media") return route.fulfill({ status: 201, json: { data: { media: { ...media[0], id: ids.movie }, workflows: [] } } })
      return route.fulfill({ status: 202, json: { data: { status: "queued", id: ids.attention } } })
    }
    const match = routes.find(([pattern]) => pattern.test(url.pathname))
    if (!match) return route.fulfill({ status: 404, json: { error: { code: "not_found", message: `mock has no ${url.pathname}` } } })
    const data = url.pathname === "/api/v1/calendar" && options.calendar ? options.calendar : match[1](url)
    return route.fulfill({ json: { data: options.shortTitles ? withShortTitles(data) : data } })
  })
  return writes
}

export type MockPlaybackData = {
  live?: unknown[]
  history?: unknown[]
  shield?: { enabled: boolean; active: boolean; live_streams: number }
  sharing_alerts?: unknown[]
}

/** Serves a playback read fixture (or a 500) for the rest of the test, overriding mockApi's default. */
export async function mockPlayback(page: Page, playback: MockPlaybackData | { status: 500 }): Promise<void> {
  await page.route("**/api/v1/system/playback**", async (route) => {
    if ("status" in playback) {
      return route.fulfill({ status: playback.status, json: { error: { code: "internal_error", message: "Playback read failed" } } })
    }
    return route.fulfill({
      json: {
        data: {
          live: playback.live ?? [],
          history: playback.history ?? [],
          shield: playback.shield ?? { enabled: true, active: false, live_streams: 0 },
          sharing_alerts: playback.sharing_alerts ?? [],
        },
      },
    })
  })
}
