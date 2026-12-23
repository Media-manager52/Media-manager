
import { ownerAttentionLimitMessage, supportBundleErrorMessage } from "@/i18n"

export type APIIdentity = { namespace: string; value: string; state?: "verified" | "candidate" | "rejected"; source?: string }
export type APIMetadataAlias = { name: string; language?: string; source: string }
export type APIMetadataNetwork = { name: string; country?: string; kind?: string; source: string }
export type APIMetadataSource = { provider: string; provider_id?: string; url?: string; role: string }
export type APIMetadataRating = { source: string; value: number; votes: number; provenance?: string }
export type APIMetadataCompany = { name: string; country?: string; kind?: string; source: string }
export type APIMetadataCredit = { name: string; role: string; character?: string; profile_url?: string; source: string }
export type APIMetadataEvent = { type: string; date: string; season_number?: number; episode_number?: number; country?: string; network?: string; confidence?: number; date_conflict: boolean; sources: string[] }
export type APIMediaMetadata = { original_title?: string; overview?: string; tagline?: string; original_language?: string; format?: string; status?: string; release_date?: string; end_date?: string; certification?: string; runtime_minutes?: number; season_count?: number; episode_count?: number; poster_url?: string; backdrop_url?: string; genres: string[]; keywords?: string[]; countries: string[]; networks: APIMetadataNetwork[]; companies?: APIMetadataCompany[]; credits?: APIMetadataCredit[]; aliases: APIMetadataAlias[]; sources: APIMetadataSource[]; ratings: APIMetadataRating[]; events: APIMetadataEvent[]; observed_at: string }
export type APIMedia = { id: string; kind: "movie" | "series"; title: string; year?: number; identities: APIIdentity[]; metadata?: APIMediaMetadata }
export type APISearchRunIndexer = { indexer_id: string; indexer_name: string; indexer_kind: string; state: string; detail?: string; retry_at?: string; completed_at?: string }
export type APISearchRun = { id: string; mode: string; state: string; started_at: string; completed_at?: string; new_candidates: number; indexers: APISearchRunIndexer[] }
/** One owner action the server says applies (or not, with a reason) to a workflow now. */
export type APIWorkflowAction = {
  action: string; operation_id: string; method: string; path: string
  effect: "read" | "write" | "provider" | "destructive"
  available: boolean; reason?: string; note?: string
  body?: Record<string, unknown>; confirmation?: string
}
export type APIWorkflow = {
  available_actions?: APIWorkflowAction[]
  root_id?: string; quality_profile_id?: string
  access_rejected_candidate_id?: string; access_rejected_release_title?: string; access_rejected_indexer_name?: string
  id: string; media_id: string; media_kind: "movie" | "series"; title: string; year?: number; variant: string; edition?: "standard" | "4k"; state: string; revision: number
  attention_code?: string; attention_detail?: string; acquisition_attempts?: number
  round_ordinal?: number; round_state?: string; round_slots_used?: number; round_attempt_limit?: number
  retry_discovery_state?: "waiting" | "ready" | "paused"; next_rescan_at?: string; last_discovery_at?: string; last_discovery_complete?: boolean
  complete_no_new_scans?: number; new_release_ready?: boolean; ready_candidate_id?: string; ready_release_title?: string; ready_indexer_name?: string; ready_first_observed_at?: string; open_next_round_allowed?: boolean; covered_by_episodes?: boolean
  retained_output_limit?: number; retained_output_count?: number; retained_output_bytes?: number; excluded_release_count?: number
  search_allowed?: boolean; search_blocked_reason?: string; adopted_replacement_confirmation_required: boolean
  /** Exactly what AltMount last reported for the in-flight attempt; absent when it reported nothing. */
  quality_profile?: string; download_percent?: number; download_stage?: string; download_observed_at?: string
  owner_action_required?: boolean
  /** The title's stored artwork, when metadata exists. */
  poster_url?: string; backdrop_url?: string
  terminal_at?: string; created_at: string; updated_at: string
}
export type APIIntegration = { id: string; kind: string; name: string; enabled: boolean; is_default: boolean; config: Record<string, unknown>; secret_ref?: string; created_at: string; updated_at: string }
export type APISeerrRoute = { id: string; seerr_instance_id: string; media_kind: "movie" | "series"; root_folder: string; library_root_id: string; quality_profile_id?: string; enabled: boolean; created_at: string; updated_at: string }
export type APISeerrObservedFolder = { media_kind: "movie" | "series"; root_folder: string; request_count: number; latest_at: string; route_id?: string; library_root_id?: string; quality_profile_id?: string; routed: boolean }
export type APISeerrRouting = { routes: APISeerrRoute[]; observed_folders: APISeerrObservedFolder[] }
export type APILibraryRoot = { id: string; media_kind: "movie" | "series"; name: string; destination_root: string; plex_visible_root: string; source_visible_root: string; plex_instance_id?: string; plex_library_id?: string; edition?: "standard" | "4k"; is_default: boolean; enabled: boolean }
export type APIQualityProfile = { id: string; media_kind: "movie" | "series"; name: string; policy_version: number; policy: Record<string, unknown>; upgrades_enabled: boolean; is_default: boolean; enabled: boolean }
export type APISetupStep = { id: "plex" | "altmount" | "usenet" | "indexer" | "movie_root" | "series_root" | "movie_profile" | "series_profile" | "metadata" | "player" | "seerr"; done: boolean; optional: boolean; detail: string }
export type APISetupStatus = { complete: boolean; secret_storage_enabled: boolean; servarr_enabled: boolean; seerr_intake_enabled: boolean; steps: APISetupStep[] }
export type APIConnectionCheck = { ok: boolean; detail: string }
export type APIPlexLibrary = { key: string; title: string; type: string; locations: string[] }
export type APISeerrWebhookStatus = { intake_running: boolean; webhook?: { webhook_url: string; enabled: boolean; managed: boolean }; detail?: string; suggested_url: string }
export type APIConnectionPatch = { name?: string; base_url?: string; allow_http?: boolean; enabled?: boolean; is_default?: boolean; category?: string; local_read_only_root?: string; authentication?: "session" | "anonymous_admin" }
export type APIQualityProfilePreset = { preset: string; name: string; description: string; managed_facts: string[]; rules: Array<Record<string, unknown>> }
export type APISubtitleVerification = { id: string; workflow_id: string; altmount_job_id: string; candidate_id: string; media_title: string; release_title: string; attempt_generation: number; status: "verified" | "unverified"; required_languages: string[]; preferred_languages: string[]; observed_languages: string[]; evidence: Record<string, unknown>; failure_reasons: string[]; retry_state: "not_needed" | "queued" | "succeeded" | "exhausted" | "no_alternate"; can_reverify: boolean; created_at: string }
export type APIRecycleEntry = { id: string; cycle_id: string; media_id: string; media_title: string; library_link_version_id?: string; adopted_file_id?: string; root_id: string; entry_kind: "link" | "real_file"; purpose: "media_delete" | "upgrade_displacement"; original_relative: string; recycle_relative: string; expected_size?: number; altmount_source_retained: boolean; purge_after: string; state: string; confirmation_required: boolean; restore_attempts: number; restore_requested_at?: string; restore_deadline_at?: string; restore_refresh_at?: string; created_at: string }
export type APIProwlarrCandidate = { id: string; import_id: string; name: string; implementation: string; base_url: string; categories: number[]; sanitized_config: Record<string, unknown>; secret_ref?: string; review_state: string; attention_detail?: string; created_instance_id?: string }
export type APIProwlarrImport = { id: string; state: string; parser_version: string; created_at: string; completed_at?: string; candidates: APIProwlarrCandidate[] }
export type APIActivity = { id: string; kind: "audit" | "workflow_transition"; actor: string; action: string; aggregate_type: string; aggregate_id?: string; detail: Record<string, unknown>; occurred_at: string; media_id?: string; title?: string; variant?: string }
export type APIDashboard = {
  background_tasks_enabled?: boolean
  counts: { movies: number; series: number; active_workflows: number; needs_attention: number; current_files: number; recycle_entries: number; pending_events: number }
  recent_workflows: APIWorkflow[]
  recent_activity: APIActivity[]
  generated_at: string
}
export type APIWeeklySummaryTitle = { title: string; kind?: string; plays: number }
export type APIWeeklySummary = {
  since: string; until: string
  plays: number; watched_seconds: number
  top_titles: APIWeeklySummaryTitle[]
  failures: number; top_failure_reason?: string; top_failure_count?: number
  problem_reports: number; self_healed: number
}
export type APIManagedFile = { id: string; media_id: string; media_kind: "movie" | "series"; title: string; year?: number; root_name: string; root_id?: string; edition?: "standard" | "4k"; destination_relative: string; source_relative: string; plex_visible_target: string; state: string; generation: number; plex_confirmed: boolean; verified_at?: string; displaced_at?: string; removed_at?: string; variant: string; origin: "altmount" | "adoption"; quality_profile: string; quality_evidence_state: "media_info" | "release_evidence" | "unassessed"; quality_evidence: Record<string, unknown>; source_size_bytes?: number; source_modified_at?: string; original_source_root?: string; adoption_batch_id?: string; plex_provider_guid?: string }
export type APIDecisionReason = { rule: string; fact?: string; decision: string; values?: string[]; score?: number; reason: string; rule_kind?: "required" | "preferred"; category?: string; evidence_state?: string }
export type APIReleaseEvidence = { fact: string; category: string; state: string; values: string[]; observed_at?: string; evidence_at?: number[] }
export type APIDecisionExplanation = { version: number; verdict: string; score: number; reasons: APIDecisionReason[]; evidence_scope: string; evidence: APIReleaseEvidence[] }
export type APIDryRunCandidate = { candidate_id: string; title: string; indexer_id: string; indexer_kind: string; evaluation: { observation_id: string; verdict: string; score: number; explanations: APIDecisionReason[] }; explanation: APIDecisionExplanation; attempted: boolean; excluded: boolean; selected: boolean; first_seen_sequence: number }
export type APIDryRunResult = { workflow_id: string; policy_version: number; profile_policy_version: number; policy_source: string; candidates: APIDryRunCandidate[]; ranked_candidate_ids: string[]; best_eligible_candidate_id?: string; limitations: string[]; generated_at: string; truncated: boolean }
// One element of release_observations.normalized_facts, which the Go store writes
// as a JSON array (json.Marshal of []releases.Fact). `values` is null when a fact
// was recorded without values.
export type APIStoredFact = { name: string; values: string[] | null; state: "observed" | "inferred" | "unknown" | "conflicting"; evidence_at?: number[] | null; observed_at?: string }
export type APIReleaseCandidate = { id: string; workflow_id: string; media_id: string; media_kind: "movie" | "series"; media_title: string; media_year?: number; variant: string; title: string; indexer_id: string; indexer_name: string; size_bytes?: number; published_at?: string; verdict?: string; score?: number; reasons: unknown[]; normalized_facts: APIStoredFact[]; problems: unknown[]; selected: boolean; observed_at: string; last_observed_at: string; decision_explanation?: APIDecisionExplanation }
export type APISourceStatus = APIIntegration & { configuration_state: "configured" | "disabled" | "awaiting_commission"; minimum_interval_ms?: number; next_allowed_at?: string; cooldown_until?: string; consecutive_failure: number; last_outcome?: string; budget_updated_at?: string; last_check_ok?: boolean; last_check_at?: string }
/** Live probe of one AltMount read-only output mount inside the API container. */
export type APIMountHealth = { integration_id: string; name: string; path: string; state: "available" | "unavailable"; detail?: string }
export type APIPlexAltMountView = { plex_id: string; plex_name: string; path: string; state: "ok" | "missing" | "unreadable" | "empty" | "unknown"; missing?: string[] }
export type APIPersistQueueStats = { name: string; depth: number; dropped: number; failed: number }
export type APISystemHealth = { database_state: string; database_latency_ms: number; schema_version: number; expected_schema: number; outbox: { pending: number; due: number; retrying: number; oldest_due_at?: string }; components: APISourceStatus[]; mounts?: APIMountHealth[]; plex_altmount?: APIPlexAltMountView[] | null; plex_altmount_checked_at?: string; persist_queues?: APIPersistQueueStats[]; checked_at: string }
export type APIMediaSeason = { number: number; monitored: boolean; prefer_season_pack: boolean; search_immediately: boolean; state: string; expected_episodes: number; released_episodes?: number; future_episodes?: number; undated_episodes?: number; workflow_id?: string; workflow_state?: string; waiting_reason?: string; last_search_at?: string; next_search_at?: string; updated_at: string; episodes?: APIMediaEpisode[] }
export type APIMediaEpisode = { number: number; title?: string; air_date?: string }
export type APIMediaDetail = { media: APIMedia; workflows: APIWorkflow[]; seasons: APIMediaSeason[]; files: APIManagedFile[] }
export type APIWantedItem = { workflow_id: string; media_id: string; media_kind: "movie" | "series"; title: string; year?: number; variant: string; gap: "missing" | "upgrade"; current_state: string; target_profile: string; upgrades_enabled: boolean; attention_detail?: string; owner_action_required?: boolean; updated_at: string }
export type APIRequestSeason = { number: number; availability: number; requested: boolean; monitored?: boolean; workflow_id?: string; workflow_state?: string }
export type APIRequest = {
  id: string; request_id: string; seerr_instance_id: string; seerr_instance_name?: string
  media_kind: "movie" | "series" | ""; title: string; year?: number; poster_url?: string; backdrop_url?: string; requester?: string
  requested_at?: string; updated_at: string
  seerr_state: string; intake_outcome?: string; intake_error?: string
  media_id?: string
  workflow_count: number; confirmed_count: number; attention_count: number
  current_state?: string; quality_profile?: string; variant?: string
  attention_code?: string; attention_detail?: string
  waiting_reason?: string; last_search_at?: string; next_search_at?: string
  lifecycle: string
  season_count: number; available_seasons: number
}
export type APIRequestDetail = { request: APIRequest; workflows: APIWorkflow[]; seasons: APIRequestSeason[]; files: APIManagedFile[] }
export type APISystemInfo = { version: string; started_at?: string; owner_only: boolean; browser_auth: string; api_auth: string; seerr_webhook_enabled: boolean; metadata_providers: Record<"tmdb" | "tvdb" | "simkl" | "imdb", string>; altmount_source_policy: string; publication_type: string; upgrade_replacement_gate: string; recycle_retention_days: number; public_edge_owner: string; machine_api_keys: boolean; api_prefix: string; checked_at: string }
export type APIDiscoverySearchResult = { id: number; mediaType: "movie" | "tv"; title?: string; name?: string; releaseDate?: string; firstAirDate?: string; overview?: string; posterPath?: string }
export type APIDiscoverySearchPage = { page: number; totalPages: number; totalResults: number; results: APIDiscoverySearchResult[] }
export type APIDiscoverySeason = { number: number; episodes: Array<{ number: number; provider_id: string; title: string; air_date: string }> }
export type APIDiscoveryDetail = { kind: "movie" | "series"; title: string; year?: number; identities: APIIdentity[]; tmdb_id: number; metadata?: APIMediaMetadata; enrichment_state: "tmdb_via_seerr" | "direct_provider_enriched"; provider_states: Record<string, string>; season?: APIDiscoverySeason }
export type APIReleaseBlock = { id: string; scope: "native_release" | "pack_release"; indexer_instance_id?: string; indexer_name?: string; media_id?: string; media_title?: string; variant?: string; native_key?: string; release_title: string; reason: string; expires_at?: string; created_at: string; created_by: string }
export type APIAdoptionItem = { id: string; batch_id: string; original_relative: string; proposed_relative?: string; media_id?: string; media_title?: string; media_year?: number; root_id?: string; quality_profile_id?: string; variant?: string; monitoring_enabled?: boolean; search_immediately?: boolean; recognized_companions: string[]; unknown_companions: string[]; review_state: "pending" | "approved" | "rejected" | "needs_attention"; execution_state: string }
export type APIAdoptionBatch = { id: string; source_root: string; media_kind: "movie" | "series"; default_root_id: string; default_quality_profile_id: string; monitoring_enabled: boolean; search_immediately: boolean; replacement_search_authorized: boolean; state: string; created_at: string; approved_at?: string; completed_at?: string; pending_items: number; approved_items: number; rejected_items: number; attention_items: number; items?: APIAdoptionItem[] }
export type APICollection = { id: string; name: string; description: string; created_at: string; updated_at: string; members: APIMedia[] }
export type APICalendarEntry = { media_id: string; media_kind: "movie" | "series"; media_title: string; poster_url?: string; backdrop_url?: string; workflow_id: string; variant: string; season: number; episode: number; episode_title?: string; air_date: string; monitored: boolean; workflow_state: string }
export type APINotificationDestination = { id: string; name: string; endpoint: string; allow_http: boolean; enabled: boolean; events: string[]; secret_ref?: string; created_at: string; updated_at: string }
export type APINotificationDelivery = { id: string; destination_id: string; destination: string; audit_event_id: string; payload: { event_id: string; action: string; aggregate_type: string; aggregate_id?: string; occurred_at: string }; state: string; attempts: number; response_status?: number; last_error?: string; created_at: string; delivered_at?: string }
export type APIImportListItem = { id: string; snapshot_id: string; ordinal: number; media_kind: "movie" | "series" | "unknown"; provider: string; provider_id: string; title: string; year?: number; state: "pending_review" | "already_cataloged" | "unsupported"; attention?: string; existing_media_id?: string }
export type APIImportListSnapshot = { id: string; import_list_id: string; source_digest: string; item_count: number; pending_count: number; existing_count: number; unsupported_count: number; created_at: string; items?: APIImportListItem[] }
export type APIImportListCounts = { total: number; pending: number; added: number; in_library: number; removed_earlier: number; failed: number }
export type APIImportList = {
  id: string; name: string; provider: "imdb_export" | "mdblist"; enabled: boolean
  movie_root_id?: string; movie_root_name?: string; movie_quality_profile_id?: string; movie_quality_profile?: string
  series_root_id?: string; series_root_name?: string; series_quality_profile_id?: string; series_quality_profile?: string
  source_owner?: string; source_slug?: string; source_url?: string
  next_sync_at?: string; last_synced_at?: string; last_sync_state?: "ok" | "failed" | "needs_configuration" | ""; last_sync_detail?: string
  entries?: APIImportListCounts
  created_at: string; updated_at: string; latest_snapshot?: APIImportListSnapshot
}
export type APIImportListEntry = {
  media_kind: "movie" | "series"; tmdb_id: number; imdb_id?: string; tvdb_id?: number; title: string; year?: number; rank: number
  state: "pending" | "added" | "in_library" | "removed_earlier" | "failed"; detail?: string; media_id?: string; attempts: number
  first_seen_at: string; last_seen_at: string; updated_at: string
}
export type APIStaleOutboxType = { event_type: string; count: number; oldest_at?: string; newest_at?: string }
export type APIStaleOutboxSummary = { older_than_days: number; cutoff: string; total: number; oldest_at?: string; newest_at?: string; by_type: APIStaleOutboxType[] }
export const loadStaleOutbox = (signal?: AbortSignal) => requestJSON<APIStaleOutboxSummary>("/api/v1/system/stale-outbox", { signal })
export const retireStaleOutbox = (olderThanDays = 30) => requestJSON<{ retired: number; older_than_days: number; cutoff: string }>("/api/v1/system/stale-outbox/retire", { method: "POST", body: JSON.stringify({ confirm: true, older_than_days: olderThanDays }) })

export type APIBackupRecord = { id: string; local_file_deleted?: boolean; automatic?: boolean; state: "queued" | "running" | "verified" | "failed"; format: string; filename?: string; size_bytes?: number; sha256?: string; schema_version?: number; attempts: number; last_error?: string; offsite_state?: "uploaded" | "failed"; offsite_key?: string; offsite_error?: string; offsite_uploaded_at?: string; created_at: string; started_at?: string; completed_at?: string }
export type APIBackupSchedule = { enabled: boolean; hour_utc: number; keep_daily: number; keep_weekly: number }
export type APIBackupOverview = { configured: boolean; key_file?: string; secret_key_file?: string; format: string; restore_verification: string; automatic_deletion: boolean; schedule?: APIBackupSchedule; production_restore: boolean; offsite: { configured: boolean; kind: string; prefix: string }; records: APIBackupRecord[] }
export type APIProblem = { code: string; area: string; level: "error" | "warning"; title: string; detail?: string; count: number; oldest_at?: string; latest_at?: string; href?: string }
export type APINotice = { code: string; level: "error" | "warning"; title: string; detail: string; href?: string }
export type APINoticeFeed = { notices: APINotice[]; checked_at: string }

export type APIErrorLogEntry = { id: string; area: string; code: string; title?: string; media_id?: string; media_kind?: string; workflow_id?: string; variant?: string; subject?: string; detail?: string; count: number; open: boolean; occurred_at: string }
export type APIErrorLog = { entries: APIErrorLogEntry[]; total: number; areas: Record<string, number>; since: string }
export type APIProblemFeed = { problems: APIProblem[]; checked_at: string }
type Envelope<T> = { data: T; meta?: { count?: number; limit?: number; offset?: number } }

export type Page<T> = { items: T[]; limit: number; offset: number; hasMore: boolean }

/** An API refusal or failure, with the server's stable code and hint when it sent them. */
export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly code?: string, readonly hint?: string) {
    super(message)
    this.name = "ApiError"
  }
}

export function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404
}

async function requestEnvelope<T>(path: string, init?: RequestInit): Promise<Envelope<T>> {
  const response = await fetch(path, {
    credentials: "same-origin",
    ...init,
    headers: { Accept: "application/json", ...(init?.body && typeof init.body === "string" ? { "Content-Type": "application/json" } : {}), ...init?.headers },
  })
  if (!response.ok) {
    let message = `Media Manager svarede HTTP ${response.status}`
    let code: string | undefined
    let hint: string | undefined
    try {
      const body = await response.json() as { error?: { message?: string; code?: string; hint?: string } }
      if (body.error?.message) message = body.error.message
      code = body.error?.code
      hint = body.error?.hint
    } catch { /* Keep the bounded HTTP error. */ }
    throw new ApiError(message, response.status, code, hint)
  }
  if (response.status === 204) return { data: undefined as T }
  return await response.json() as Envelope<T>
}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  return (await requestEnvelope<T>(path, init)).data
}

async function requestPage<T>(path: string, limit: number, offset: number, signal?: AbortSignal): Promise<Page<T>> {
  const envelope = await requestEnvelope<T[] | null>(path, { signal })
  const items = envelope.data ?? []
  return { items, limit, offset, hasMore: items.length >= limit }
}

/** `root_ids` are the library folders holding a file of the title; `added_at` is when its newest file was verified. */
export type APIMediaStatus = { media_id: string; in_plex: boolean; missing: number; attention: boolean; root_ids?: string[]; added_at?: string }

/** The server accepts at most this many characters in a library search or title guess. */
export const maxSearchText = 200

/** Bounds a search string by Unicode code point, matching the server's rune limit. */
export const clampSearchText = (value: string): string => Array.from(value).slice(0, maxSearchText).join("")

/** Server-side library search (titles, original titles, aliases, exact year), optionally one media kind. */
export const searchCatalogMedia = async (query: string, limit = 6, signal?: AbortSignal, kind?: "movie" | "series"): Promise<APIMedia[]> =>
  await requestJSON<APIMedia[] | null>(`/api/v1/media?q=${encodeURIComponent(clampSearchText(query))}&limit=${limit}${kind ? `&kind=${kind}` : ""}`, { signal }) ?? []

/** One title guess parsed from a filename, sent in a bounded batch for exact matching. */
export type APIMediaTitleGuess = { title: string; year?: number }
/** The small identity returned when a filename guess exactly matches an active library title. */
export type APIMediaTitleCandidate = { id: string; kind: "movie" | "series"; title: string; year?: number }
export type APIMediaTitleMatch = { title: string; year?: number; media?: APIMediaTitleCandidate }
export const titleMatchBatchLimit = 50

/**
 * Matches up to 50 deduplicated filename title guesses against one kind of the
 * active library in one request. Only exact title matches come back.
 */
export const matchMediaTitles = async (kind: "movie" | "series", guesses: APIMediaTitleGuess[], signal?: AbortSignal): Promise<APIMediaTitleMatch[]> => {
  const unique: APIMediaTitleGuess[] = []
  const seen = new Set<string>()
  for (const guess of guesses) {
    const title = clampSearchText(guess.title.trim())
    if (!title) continue
    const key = `${title.toLowerCase()}\u0000${guess.year ?? ""}`
    if (seen.has(key)) continue
    seen.add(key)
    unique.push(guess.year ? { title, year: guess.year } : { title })
    if (unique.length >= titleMatchBatchLimit) break
  }
  if (unique.length === 0) return []
  return await requestJSON<APIMediaTitleMatch[] | null>("/api/v1/media/title-matches", {
    method: "POST",
    body: JSON.stringify({ kind, guesses: unique }),
    signal,
  }) ?? []
}

const identityBatchLimit = 50

const cleanTMDBIDs = (ids: number[]) => [...new Set(ids.filter((id) => Number.isInteger(id) && id > 0))].slice(0, identityBatchLimit)
const cleanIMDbIDs = (ids: string[]) => [...new Set(ids.map((id) => id.trim().toLowerCase()).filter((id) => /^tt\d{7,12}$/.test(id)))].slice(0, identityBatchLimit)

/** Looks up active library items matching verified TMDB and/or IMDb IDs in one bounded call (up to 50 of each). */
export const loadMediaByIdentities = async ({ tmdbIDs = [], imdbIDs = [] }: { tmdbIDs?: number[]; imdbIDs?: string[] }, signal?: AbortSignal): Promise<APIMedia[]> => {
  const tmdb = cleanTMDBIDs(tmdbIDs)
  const imdb = cleanIMDbIDs(imdbIDs)
  const parts: string[] = []
  if (tmdb.length > 0) parts.push(`tmdb_ids=${tmdb.join(",")}`)
  if (imdb.length > 0) parts.push(`imdb_ids=${imdb.join(",")}`)
  if (parts.length === 0) return []
  return await requestJSON<APIMedia[] | null>(`/api/v1/media?${parts.join("&")}`, { signal }) ?? []
}

/** Looks up active library items matching a batch of numeric TMDB IDs (up to 50). */
export const loadMediaByTMDBIDs = (tmdbIDs: number[], signal?: AbortSignal): Promise<APIMedia[]> => loadMediaByIdentities({ tmdbIDs }, signal)

/** Looks up active library items matching a batch of IMDb IDs (up to 50). */
export const loadMediaByIMDbIDs = (imdbIDs: string[], signal?: AbortSignal): Promise<APIMedia[]> => loadMediaByIdentities({ imdbIDs }, signal)

export type APILibraryEntry = APIMedia & { status?: APIMediaStatus }
export type APILibraryKindCounts = { all: number; movies: number; series: number }
export type APILibraryStatusCounts = { all: number; missing: number; attention: number; not_fetched: number }
export type APILibraryFolderCount = { root_id: string; count: number }
export type APILibraryPage = {
  items: APILibraryEntry[]; total: number; limit: number; offset: number
  kind_counts: APILibraryKindCounts; status_counts: APILibraryStatusCounts
  folders: APILibraryFolderCount[]; unknown: number
}
export type APILibraryKind = "movie" | "series"
export type APILibraryStatus = "missing" | "attention" | "not_fetched"
export type APILibrarySort = "title" | "added" | "year_desc" | "year_asc"
export type APILibraryParams = {
  q?: string; kind?: APILibraryKind; status?: APILibraryStatus; folder?: string
  sort?: APILibrarySort; limit?: number; offset?: number
}

/** One server-side page of the library with status, counts and folder counts. */
export const loadLibraryPage = async (params: APILibraryParams, signal?: AbortSignal): Promise<APILibraryPage> => {
  const query = new URLSearchParams()
  const text = params.q ? clampSearchText(params.q) : ""
  if (text) query.set("q", text)
  if (params.kind) query.set("kind", params.kind)
  if (params.status) query.set("status", params.status)
  if (params.folder) query.set("folder", params.folder)
  if (params.sort) query.set("sort", params.sort)
  if (params.limit) query.set("limit", String(params.limit))
  if (params.offset) query.set("offset", String(params.offset))
  return await requestJSON<APILibraryPage>(`/api/v1/library?${query}`, { signal })
}

export type APIRecentAddition = { media_id: string; media_kind: "movie" | "series"; title: string; year?: number; poster_url?: string; backdrop_url?: string; variant: string; edition?: "standard" | "4k"; added_at: string }
export const loadRecentAdditions = async (signal?: AbortSignal) => await requestJSON<APIRecentAddition[] | null>("/api/v1/media/recent?limit=12", { signal }) ?? []
export type APIGapTitle = { media_id: string; title: string; year?: number; tmdb_id?: string; poster_url?: string; root_id?: string; quality_profile_id?: string; metadata_at?: string }
export type APISeriesGap = APIGapTitle & { season_count: number; status?: string; known_seasons: number[]; new_seasons: number[]; older_seasons: number[]; stopped_seasons: number[] }
export type APIMovieGap = APIGapTitle & { last_state?: string; last_at?: string }
export type APILibraryGaps = { series: APISeriesGap[]; movies: APIMovieGap[] }
export const loadLibraryGaps = async (signal?: AbortSignal): Promise<APILibraryGaps> => {
  const data = await requestJSON<APILibraryGaps | null>("/api/v1/media/gaps", { signal })
  return { series: data?.series ?? [], movies: data?.movies ?? [] }
}
export type APIStremioAddon = { enabled: boolean; shared_links_enabled?: boolean; version?: string; manifest_url?: string; configure_url?: string; kids_manifest_url?: string; kids_configure_url?: string; error?: string }
export const loadStremioAddon = (signal?: AbortSignal) => requestJSON<APIStremioAddon>("/api/v1/settings/stremio", { signal })
export const updateStremioSettings = (sharedLinksEnabled: boolean) => requestJSON<APIStremioAddon>("/api/v1/settings/stremio", { method: "PATCH", body: JSON.stringify({ shared_links_enabled: sharedLinksEnabled }) })
export type APIPlaybackSession = {
  id: string; viewer_id?: string; viewer: string; profile: string; kind: string; title: string; year?: number; season?: number; episode?: number; imdb?: string; poster?: string
  release?: string; source: string; quality?: string; size_bytes?: number; position_bytes: number; duration_seconds?: number; bytes_sent: number
  bits_per_second: number; peak_bits_per_second?: number; ttfb_ms?: number; failure_code?: string; indexer?: string
  state: "playing" | "paused" | "stopped"; device?: string; address?: string; started_at: string; last_activity: string; ended_at?: string
}
export type APIPlaybackShield = { enabled: boolean; active: boolean; live_streams: number }
export type APIViewerSharingAlert = { viewer_id: string; viewer: string; profile: string; addresses: string[]; titles?: string[]; first_seen: string; last_seen: string }
export type APIPlayback = { live: APIPlaybackSession[]; history: APIPlaybackSession[]; shield?: APIPlaybackShield; sharing_alerts?: APIViewerSharingAlert[] }
export const loadLivePlayback = (signal?: AbortSignal) => requestJSON<APIPlayback>("/api/v1/system/playback?live_only=true", { signal })
export const loadPlayback = (days = 30, signal?: AbortSignal) => requestJSON<APIPlayback>(`/api/v1/system/playback?days=${days}`, { signal })
export const terminatePlayback = (sessionID: string) => requestJSON<{ terminated: boolean; cancelled_requests: number }>("/api/v1/system/playback/terminate", { method: "POST", body: JSON.stringify({ session_id: sessionID }) })
export const clearSharedPlaybackHistory = () => requestJSON<{ removed: number }>("/api/v1/system/playback/shared-history", { method: "DELETE" })
export type StreamDevice = "" | "4k" | "hd" | "mobile"
export type StreamLanguage = "" | "danish_audio" | "danish_subtitles"
export type APIStremioViewer = { max_concurrent_streams?: number; device?: StreamDevice; language?: StreamLanguage; name: string; profile: "main" | "teen" | "kids"; manifest_url: string; portal_url?: string; created_at: string; dolby_vision?: "yes" | "no" | ""; expires_at?: string; needs_new_address?: boolean }
export const loadStremioViewers = (signal?: AbortSignal) => requestJSON<APIStremioViewer[]>("/api/v1/settings/stremio/viewers", { signal })
export const createStremioViewer = (name: string, profile: string, expiresInHours = 0) => requestJSON<APIStremioViewer>("/api/v1/settings/stremio/viewers", { method: "POST", body: JSON.stringify(expiresInHours ? { name, profile, expires_in_hours: expiresInHours } : { name, profile }) })
export const renameStremioViewer = (name: string, newName: string) => requestJSON<APIStremioViewer>(`/api/v1/settings/stremio/viewers/${encodeURIComponent(name)}`, { method: "PATCH", body: JSON.stringify({ name: newName }) })
export const setStremioPlayback = (name: string, setting: { dolby_vision: "yes" | "no" | "" } | { device: StreamDevice } | { language: StreamLanguage } | { max_concurrent_streams: number } | { profile: "teen" | "kids" } | { expires_in_hours: number }) => requestJSON<APIStremioViewer>(`/api/v1/settings/stremio/viewers/${encodeURIComponent(name)}`, { method: "PATCH", body: JSON.stringify(setting) })
export const deleteStremioViewer = (name: string) => requestJSON<void>(`/api/v1/settings/stremio/viewers/${encodeURIComponent(name)}`, { method: "DELETE" })
export const loadMediaStatus = async (signal?: AbortSignal) => await requestJSON<APIMediaStatus[] | null>("/api/v1/media/status", { signal }) ?? []

/** All owner-decision workflows, independent of the active-list window. */
export async function loadAttentionWorkflows(signal?: AbortSignal): Promise<APIWorkflow[]> {
  const pageSize = 500
  const maxPages = 20
  const workflows: APIWorkflow[] = []
  for (let page = 0; page < maxPages; page += 1) {
    const offset = page * pageSize
    const batch = await requestJSON<APIWorkflow[] | null>(`/api/v1/workflows?attention=true&limit=${pageSize}&offset=${offset}`, { signal }) ?? []
    workflows.push(...batch)
    if (batch.length < pageSize) return workflows
  }
  throw new Error(ownerAttentionLimitMessage(pageSize * maxPages))
}
export const loadWorkflow = (id: string, signal?: AbortSignal) => requestJSON<APIWorkflow>(`/api/v1/workflows/${encodeURIComponent(id)}`, { signal })
export const loadWorkflowSearches = async (id: string, signal?: AbortSignal) => await requestJSON<APISearchRun[] | null>(`/api/v1/workflows/${encodeURIComponent(id)}/searches?limit=10`, { signal }) ?? []
export const loadIntegrations = async (signal?: AbortSignal) => await requestJSON<APIIntegration[] | null>("/api/v1/settings/integrations", { signal }) ?? []
export const loadLibraryRoots = async (signal?: AbortSignal) => await requestJSON<APILibraryRoot[] | null>("/api/v1/settings/library-roots", { signal }) ?? []
export const loadQualityProfiles = async (signal?: AbortSignal) => await requestJSON<APIQualityProfile[] | null>("/api/v1/settings/quality-profiles", { signal }) ?? []
export const loadQualityProfilePresets = async (signal?: AbortSignal) => await requestJSON<APIQualityProfilePreset[] | null>("/api/v1/settings/quality-profile-presets", { signal }) ?? []
export const loadWorkflowVerifications = async (workflowID: string, signal?: AbortSignal) => await requestJSON<APISubtitleVerification[] | null>(`/api/v1/acquisition-verifications?limit=1&workflow_id=${encodeURIComponent(workflowID)}`, { signal }) ?? []
export const loadRecycle = async (signal?: AbortSignal) => await requestJSON<APIRecycleEntry[] | null>("/api/v1/recycle", { signal }) ?? []
export const loadDashboard = (signal?: AbortSignal) => requestJSON<APIDashboard>("/api/v1/dashboard", { signal })
export const loadWeeklySummary = (signal?: AbortSignal) => requestJSON<APIWeeklySummary>("/api/v1/overview/weekly-summary", { signal })
export const loadActivity = async (signal?: AbortSignal) => await requestJSON<APIActivity[] | null>("/api/v1/activity?limit=300", { signal }) ?? []
export const loadReleaseCandidates = async (signal?: AbortSignal) => await requestJSON<APIReleaseCandidate[] | null>("/api/v1/intelligence/releases?limit=300", { signal }) ?? []
export const loadWorkflowDryRun = (workflowId: string, signal?: AbortSignal) => requestJSON<APIDryRunResult>(`/api/v1/workflows/${encodeURIComponent(workflowId)}/candidates/dry-run`, { signal })
export const loadSources = async (signal?: AbortSignal) => await requestJSON<APISourceStatus[] | null>("/api/v1/sources", { signal }) ?? []
export const loadSystemHealth = (signal?: AbortSignal) => requestJSON<APISystemHealth>("/api/v1/system/health", { signal })
export const loadMediaDetail = (id: string, signal?: AbortSignal) => requestJSON<APIMediaDetail>(`/api/v1/media/${encodeURIComponent(id)}/detail`, { signal })
export const loadRequests = async (signal?: AbortSignal) => await requestJSON<APIRequest[] | null>("/api/v1/requests?limit=300", { signal }) ?? []
export const loadRequestsPage = async ({ limit = 300, offset = 0, signal }: { limit?: number; offset?: number; signal?: AbortSignal } = {}): Promise<Page<APIRequest>> => requestPage<APIRequest>(`/api/v1/requests?limit=${limit}&offset=${offset}`, limit, offset, signal)
export const loadRequest = (id: string, signal?: AbortSignal) => requestJSON<APIRequestDetail>(`/api/v1/requests/${encodeURIComponent(id)}`, { signal })
export const loadSystemInfo = (signal?: AbortSignal) => requestJSON<APISystemInfo>("/api/v1/system/info", { signal })
export const searchMetadata = (query: string, page = 1, signal?: AbortSignal) => requestJSON<APIDiscoverySearchPage>(`/api/v1/discovery/search?query=${encodeURIComponent(query)}&page=${page}`, { signal })
export const loadDiscoveryMetadata = (kind: "movie" | "tv", tmdbID: number, season?: number, signal?: AbortSignal) => requestJSON<APIDiscoveryDetail>(`/api/v1/discovery/${kind}/${tmdbID}${season === undefined ? "" : `?season=${season}`}`, { signal })
export const loadReleaseBlocks = async (signal?: AbortSignal) => await requestJSON<APIReleaseBlock[] | null>("/api/v1/blocklist?limit=300", { signal }) ?? []
export const loadAdoptionBatches = async (signal?: AbortSignal) => await requestJSON<APIAdoptionBatch[] | null>("/api/v1/adoption?limit=100", { signal }) ?? []
export const loadAdoptionBatch = (id: string, signal?: AbortSignal) => requestJSON<APIAdoptionBatch>(`/api/v1/adoption/${encodeURIComponent(id)}`, { signal })
export const loadCollections = async (signal?: AbortSignal) => await requestJSON<APICollection[] | null>("/api/v1/collections?limit=100", { signal }) ?? []
// The calendar shows the last week and what is coming. The range starts there
// (not at the server's 30-day default), so 500 rows cannot be used up by old
// episodes and push the upcoming ones out.
export const calendarRangeStart = (now = new Date()) => new Date(now.getTime() - 8 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10)
export const loadCalendar = async (signal?: AbortSignal) => await requestJSON<APICalendarEntry[] | null>(`/api/v1/calendar?from=${calendarRangeStart()}&limit=500`, { signal }) ?? []
export const loadNotificationDestinations = async (signal?: AbortSignal) => await requestJSON<APINotificationDestination[] | null>("/api/v1/settings/notifications", { signal }) ?? []
export const loadNotificationDeliveries = async (signal?: AbortSignal) => await requestJSON<APINotificationDelivery[] | null>("/api/v1/notifications/deliveries?limit=300", { signal }) ?? []
export const loadImportLists = async (signal?: AbortSignal) => await requestJSON<APIImportList[] | null>("/api/v1/import-lists", { signal }) ?? []
export const loadImportList = (id: string, signal?: AbortSignal) => requestJSON<APIImportList>(`/api/v1/import-lists/${encodeURIComponent(id)}`, { signal })
export const loadBackups = (signal?: AbortSignal) => requestJSON<APIBackupOverview>("/api/v1/backups", { signal })
export const loadProblems = (signal?: AbortSignal) => requestJSON<APIProblemFeed>("/api/v1/problems", { signal })
export const loadNotices = (signal?: AbortSignal) => requestJSON<APINoticeFeed>("/api/v1/notices", { signal })
export const loadErrorLog = (filter: { area: string; q: string }, signal?: AbortSignal) => {
  const query = new URLSearchParams({ limit: "500" })
  if (filter.area) query.set("area", filter.area)
  if (filter.q) query.set("q", filter.q)
  return requestJSON<APIErrorLog>(`/api/v1/errors?${query}`, { signal })
}
export const loadSupportBundle = async () => {
  const response = await fetch("/api/v1/problems/support", { credentials: "same-origin" })
  if (!response.ok) throw new Error(supportBundleErrorMessage(response.status))
  return await response.text()
}

export type CreateMediaInput = {
  kind: "movie" | "series"
  title: string
  year?: number
  identities: Array<APIIdentity & { state: "verified"; source: string }>
  metadata?: APIMediaMetadata
  search_immediately: boolean
  root_id?: string
  quality_profile_id?: string
  download_client_id?: string
  seasons?: Array<{ number: number; monitored: boolean; search_immediately: boolean; prefer_season_pack: boolean; episodes: Array<{ number: number; provider_id?: string; provider_episode_id?: string; title?: string; air_date?: string }> }>
}

export const createMedia = (input: CreateMediaInput) => requestJSON<{ media: APIMedia; workflows: APIWorkflow[] }>("/api/v1/media", { method: "POST", body: JSON.stringify(input) })
export type CreateMediaWorkflowInput = {
  root_id?: string; quality_profile_id?: string; search_immediately: boolean
  season?: { number: number; monitored: boolean; search_immediately: boolean; prefer_season_pack: boolean; episodes: Array<{ number: number; provider_episode_id?: string; title?: string; air_date?: string }> }
}
export const createMediaWorkflow = (mediaId: string, input: CreateMediaWorkflowInput) => requestJSON<APIWorkflow>(`/api/v1/media/${encodeURIComponent(mediaId)}/workflows`, { method: "POST", body: JSON.stringify(input) })
/**
 * The input that adds one season to a series: the season is frozen from TMDB's
 * exact episode list, never a guessed count.
 */
export async function seasonWorkflowInput(tmdbID: number, number: number, base: Omit<CreateMediaWorkflowInput, "season">): Promise<CreateMediaWorkflowInput> {
  const snapshot = await loadDiscoveryMetadata("tv", tmdbID, number)
  if (!snapshot.season || snapshot.season.episodes.length === 0) throw new Error(`TMDB har ingen afsnitsliste for sæson ${number}.`)
  return {
    ...base,
    season: { number, monitored: true, search_immediately: base.search_immediately, prefer_season_pack: true, episodes: snapshot.season.episodes.map((episode) => ({ number: episode.number, provider_episode_id: episode.provider_id, title: episode.title, air_date: episode.air_date })) },
  }
}
export const refreshMediaMetadata = (id: string) => requestJSON<{ media: APIMedia; enrichment_state: APIDiscoveryDetail["enrichment_state"]; provider_states: Record<string, string> }>(`/api/v1/media/${encodeURIComponent(id)}/metadata/refresh`, { method: "POST" })
/** Moves the title's links to the recycle bin; cancelOpenWork first stops waiting, searching and monitoring work. */
export const recycleMedia = (id: string, cancelOpenWork = false) => requestJSON<APIRecycleEntry[]>(`/api/v1/media/${encodeURIComponent(id)}${cancelOpenWork ? "?cancel_open_work=true" : ""}`, { method: "DELETE" })
export type APIMediaRelocation = { media_id: string; root_id: string; workflows: number; moved: number }
export const relocateMedia = (id: string, rootId: string) => requestJSON<APIMediaRelocation>(`/api/v1/media/${encodeURIComponent(id)}/relocate`, { method: "POST", body: JSON.stringify({ root_id: rootId }) })
export const restoreRecycle = (id: string) => requestJSON<{ status: string; id: string }>(`/api/v1/recycle/${encodeURIComponent(id)}/restore`, { method: "POST" })
export const restoreAdoptedFiles = (id: string, confirmation: string) => requestJSON<{ status: string; id: string }>(`/api/v1/recycle/${encodeURIComponent(id)}/restore-adopted`, { method: "POST", body: JSON.stringify({ confirmation }) })
export const confirmRealFilePurge = (id: string, confirmation: string) => requestJSON<{ status: string; id: string }>(`/api/v1/recycle/${encodeURIComponent(id)}/confirm-purge`, { method: "POST", body: JSON.stringify({ confirmation }) })
export const createIntegration = (input: Omit<APIIntegration, "id" | "created_at" | "updated_at">) => requestJSON<APIIntegration>("/api/v1/settings/integrations", { method: "POST", body: JSON.stringify(input) })
export type APIRecommendedStep = { id: "movie_root" | "series_root" | "movie_profile" | "series_profile"; state: "exists" | "create" | "created" | "blocked"; name?: string; reason?: string; detail?: string; root?: Omit<APILibraryRoot, "id"> & { id?: string }; source_proven?: boolean; creates_plex_library?: boolean }
export type APIRecommendedReport = { applied: boolean; steps: APIRecommendedStep[] }
export const runRecommendedSetup = (apply: boolean) => requestJSON<APIRecommendedReport>("/api/v1/setup/recommended", { method: "POST", body: JSON.stringify({ apply }) })
export type APIPlexAccessChange = { kind: "add_folder" | "set_propagation" | "add_library_path" | "create_library"; purpose: "altmount" | "movies" | "tv"; path: string; library?: string }
export type APIPlexAccessPlan = { plex_container?: string; candidates?: string[]; changes: APIPlexAccessChange[]; plex_paths: Record<string, string>; restart: boolean; applied: boolean; problem?: "choose_plex" }
/** "Ret Plex": the Cosmos API token is sent for this request only and never stored. */
export const fixPlexAccess = (input: { cosmos_host: string; cosmos_api_key: string; plex_container?: string; apply: boolean }) => requestJSON<APIPlexAccessPlan>("/api/v1/setup/plex-access", { method: "POST", body: JSON.stringify(input) })
export const loadSetupStatus = (signal?: AbortSignal) => requestJSON<APISetupStatus>("/api/v1/setup/status", { signal })
export const saveIntegrationSecret = (id: string, value: string) => requestJSON<APIIntegration>(`/api/v1/settings/integrations/${encodeURIComponent(id)}/secret`, { method: "PUT", body: JSON.stringify({ value }) })
export const updateIntegrationConnection = (id: string, patch: APIConnectionPatch) => requestJSON<APIIntegration>(`/api/v1/settings/integrations/${encodeURIComponent(id)}/connection`, { method: "PATCH", body: JSON.stringify(patch) })
export const checkIntegration = (id: string) => requestJSON<APIConnectionCheck>(`/api/v1/settings/integrations/${encodeURIComponent(id)}/check`, { method: "POST" })
export type APIPlexLoginStarted = { id: string; auth_url: string; expires_at: string }
export type APIPlexLoginAddress = { uri: string; local: boolean; relay: boolean; reachable: boolean; detail?: string }
export type APIPlexLoginServer = { id: string; name: string; owned: boolean; addresses: APIPlexLoginAddress[] | null; recommended?: string }
export type APIPlexLoginStatus = { state: "waiting" | "approved"; servers: APIPlexLoginServer[] | null }
export type APIPlexLoginConnected = { integration: APIIntegration; created: boolean; check: APIConnectionCheck }
export const startPlexLogin = () => requestJSON<APIPlexLoginStarted>("/api/v1/setup/plex/login", { method: "POST" })
export const pollPlexLogin = (id: string, signal?: AbortSignal) => requestJSON<APIPlexLoginStatus>(`/api/v1/setup/plex/login/${encodeURIComponent(id)}`, { signal })
export const connectPlexLogin = (id: string, input: { server_id: string; uri?: string; integration_id?: string }) => requestJSON<APIPlexLoginConnected>(`/api/v1/setup/plex/login/${encodeURIComponent(id)}/connect`, { method: "POST", body: JSON.stringify(input) })
export const loadPlexLibraries = async (id: string, signal?: AbortSignal) => await requestJSON<APIPlexLibrary[] | null>(`/api/v1/settings/integrations/${encodeURIComponent(id)}/plex-libraries`, { signal }) ?? []
export const loadSeerrWebhook = (id: string, signal?: AbortSignal) => requestJSON<APISeerrWebhookStatus>(`/api/v1/settings/integrations/${encodeURIComponent(id)}/seerr-webhook`, { signal })
export const configureSeerrWebhook = (id: string, webhookURL: string) => requestJSON<APISeerrWebhookStatus>(`/api/v1/settings/integrations/${encodeURIComponent(id)}/seerr-webhook`, { method: "POST", body: JSON.stringify({ webhook_url: webhookURL }) })
export const commissionIntegration = (id: string) => requestJSON<APIIntegration>(`/api/v1/settings/integrations/${encodeURIComponent(id)}/commission`, { method: "POST" })
export type APIOldBoysCredentialStatus = { available: boolean; configured: boolean; enabled?: boolean; updated_at?: string }
export const commissionOldBoys = () => requestJSON<APIIntegration>("/api/v1/settings/oldboys/commission", { method: "POST" })
export const loadOldBoysCredentialStatus = (signal?: AbortSignal) => requestJSON<APIOldBoysCredentialStatus>("/api/v1/settings/oldboys/credentials", { signal })
export const saveOldBoysCredentials = (input: { api_token: string; pass_key: string; rss_key: string }) => requestJSON<APIOldBoysCredentialStatus>("/api/v1/settings/oldboys/credentials", { method: "PUT", body: JSON.stringify(input) })
export const loadSeerrRouting = (instanceID: string) => requestJSON<APISeerrRouting>(`/api/v1/settings/integrations/${encodeURIComponent(instanceID)}/seerr-routes`)
export const saveSeerrRoute = (instanceID: string, input: { media_kind: "movie" | "series"; root_folder: string; library_root_id: string; quality_profile_id?: string }) => requestJSON<APISeerrRoute>(`/api/v1/settings/integrations/${encodeURIComponent(instanceID)}/seerr-routes`, { method: "POST", body: JSON.stringify(input) })
export const deleteSeerrRoute = (instanceID: string, routeID: string) => requestJSON<void>(`/api/v1/settings/integrations/${encodeURIComponent(instanceID)}/seerr-routes/${encodeURIComponent(routeID)}`, { method: "DELETE" })
export const createLibraryRoot = (input: Omit<APILibraryRoot, "id">) => requestJSON<APILibraryRoot>("/api/v1/settings/library-roots", { method: "POST", body: JSON.stringify(input) })
export const createQualityProfile = (input: Omit<APIQualityProfile, "id">) => requestJSON<APIQualityProfile>("/api/v1/settings/quality-profiles", { method: "POST", body: JSON.stringify(input) })
export type APIProfileDeletion = { status: string; moved: { name: string; replaced_by?: string; moved_titles: number; moved_files: number; moved_settings: number } }
/** Deletes a profile; replaceWith names the profile every title, file and rule moves to first. */
export const deleteQualityProfile = (id: string, replaceWith?: string) =>
  requestJSON<APIProfileDeletion>(`/api/v1/settings/quality-profiles/${encodeURIComponent(id)}${replaceWith ? `?replace_with=${encodeURIComponent(replaceWith)}` : ""}`, { method: "DELETE" })
export const deleteLibraryRoot = (id: string) => requestJSON<unknown>(`/api/v1/settings/library-roots/${encodeURIComponent(id)}`, { method: "DELETE" })
export type APIUsenetServer = {
  id: string; name?: string; host: string; port: number; username: string; max_connections: number; tls: boolean; insecure_tls: boolean
  password_set: boolean; enabled: boolean; is_backup_provider: boolean; last_rtt_ms: number; quota_bytes: number; quota_period_hours: number; account_expiration_date?: string
}
export type APIUsenetServers = { altmount: { id: string; name: string }; servers: APIUsenetServer[] | null }
export type APIUsenetServerInput = {
  name?: string; host?: string; port?: number; username?: string; password?: string; max_connections?: number; tls?: boolean; insecure_tls?: boolean
  enabled?: boolean; is_backup_provider?: boolean; quota_bytes?: number; quota_period_hours?: number; account_expiration_date?: string
}
export type APIUsenetServerTest = { ok: boolean; detail?: string; rtt_ms?: number }
export type APIAltMountServerLive = { id: string; host: string; state: string; used_connections: number; max_connections: number; error_count: number; failure_reason: string; current_speed_bytes_per_sec: number; ping_ms: number; missing_warning: boolean; byte_count_24h: number; quota_bytes: number; quota_used: number; quota_reset_at?: string; quota_exceeded: boolean }
export type APIAltMountServerStatus = { id: string; name?: string; host: string; enabled: boolean; is_backup_provider: boolean; live?: APIAltMountServerLive; quota_set: boolean }
export type APIAltMountStream = { file: string; title?: { media_id: string; kind: string; title: string; year?: number; variant?: string }; source: string; status: string; started_at: string; last_activity: string; total_size: number; current_offset: number; bytes_per_second: number }
export type APIAltMountStatus = { altmount: { id: string; name: string }; version?: string; build: "media_manager" | "standard" | "unknown"; can_switch: boolean; drive?: { status: string; healthy: boolean; path: string }; download_speed_bytes_per_sec: number; bytes_downloaded_24h: number; servers: APIAltMountServerStatus[]; streams: APIAltMountStream[]; unavailable: string[]; checked_at: string }
export const loadAltMountStatus = (signal?: AbortSignal) => requestJSON<APIAltMountStatus>("/api/v1/system/altmount", { signal })
export type APIAltMountSwitchPlan = { container?: string; candidates?: string[]; current_image?: string; current_version?: string; new_image: string; base_version: string; already_media_manager: boolean; applied: boolean; new_version?: string; problem?: "choose_altmount" }
/** "Skift til Media Managers AltMount": the Cosmos API token is sent for this request only and never stored. */
export const switchAltMount = (input: { cosmos_host: string; cosmos_api_key: string; altmount_container?: string; apply: boolean }) => requestJSON<APIAltMountSwitchPlan>("/api/v1/system/altmount/switch", { method: "POST", body: JSON.stringify(input) })
export const loadUsenetServers = (signal?: AbortSignal) => requestJSON<APIUsenetServers>("/api/v1/settings/usenet-servers", { signal })
export const createUsenetServer = (input: APIUsenetServerInput) => requestJSON<APIUsenetServer>("/api/v1/settings/usenet-servers", { method: "POST", body: JSON.stringify(input) })
export const updateUsenetServer = (id: string, input: APIUsenetServerInput) => requestJSON<APIUsenetServer>(`/api/v1/settings/usenet-servers/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(input) })
export const deleteUsenetServer = (id: string) => requestJSON<unknown>(`/api/v1/settings/usenet-servers/${encodeURIComponent(id)}`, { method: "DELETE" })
export const reorderUsenetServers = (ids: string[]) => requestJSON<unknown>("/api/v1/settings/usenet-servers/order", { method: "PUT", body: JSON.stringify({ ids }) })
export const testUsenetServer = (input: { host: string; port: number; username: string; password: string; tls: boolean; insecure_tls: boolean }) =>
  requestJSON<APIUsenetServerTest>("/api/v1/settings/usenet-servers/test", { method: "POST", body: JSON.stringify(input) })
export const deleteIntegration = (id: string) => requestJSON<unknown>(`/api/v1/settings/integrations/${encodeURIComponent(id)}`, { method: "DELETE" })
export const updateQualityProfile = (id: string, input: Omit<APIQualityProfile, "id">) => requestJSON<APIQualityProfile>(`/api/v1/settings/quality-profiles/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(input) })
export type APIPolicyApplication = { profile_id: string; policy_version: number; applied: number; skipped: number }
export const applyQualityProfilePolicy = (id: string) => requestJSON<APIPolicyApplication>(`/api/v1/settings/quality-profiles/${encodeURIComponent(id)}/apply-policy`, { method: "POST" })
export const applyQualityProfilePreset = (id: string, preset: string, policyVersion: number) => requestJSON<APIQualityProfile>(`/api/v1/settings/quality-profiles/${encodeURIComponent(id)}/preset`, { method: "POST", body: JSON.stringify({ preset, policy_version: policyVersion }) })
export const createExistingWorkflow = (mediaId: string, input: Record<string, unknown>) => requestJSON<Record<string, unknown>>(`/api/v1/media/${encodeURIComponent(mediaId)}/workflows`, { method: "POST", body: JSON.stringify(input) })
export const retryAccessRejectedRelease = (workflow: APIWorkflow) => requestJSON<{ status: string; id: string }>(`/api/v1/workflows/${encodeURIComponent(workflow.id)}/retry-access-rejected-release`, { method: "POST", body: JSON.stringify({ candidate_id: workflow.access_rejected_candidate_id, revision: workflow.revision }) })
export const searchWorkflow = (id: string, adoptedReplacementConfirmation = "") => requestJSON<{ status: string; id: string }>(`/api/v1/workflows/${encodeURIComponent(id)}/search`, { method: "POST", body: JSON.stringify({ adopted_replacement_confirmation: adoptedReplacementConfirmation }) })
export const openAcquisitionRound = (id: string) => requestJSON<{ status: string; id: string }>(`/api/v1/workflows/${encodeURIComponent(id)}/acquisition-rounds`, { method: "POST" })
export const reconcileAltMount = (id: string) => requestJSON<{ status: string; id: string }>(`/api/v1/workflows/${encodeURIComponent(id)}/reconcile-altmount`, { method: "POST" })
export const reverifyRetainedOutput = (workflowID: string, jobID: string) => requestJSON<{ status: string; workflow_id: string; job_id: string }>(`/api/v1/workflows/${encodeURIComponent(workflowID)}/reverify-retained-output`, { method: "POST", body: JSON.stringify({ job_id: jobID }) })
/** Sends the owner's decision to Seerr for a request still pending there; intake then re-reads Seerr. */
export const decideRequest = (id: string, decision: "approve" | "decline") => requestJSON<{ status: "approved" | "declined"; request_id: string; seerr_status: number }>(`/api/v1/requests/${encodeURIComponent(id)}/${decision}`, { method: "POST" })
/** Re-queues exact-path Plex confirmation for every timed-out publication; never a library-wide scan. */
export const reconfirmTimedOutPlex = () => requestJSON<{ queued: string[]; skipped: Array<{ workflow_id: string; reason: string }> }>("/api/v1/plex/reconfirm-timed-out", { method: "POST" })
export const cancelWorkflow = (id: string) => requestJSON<Record<string, unknown>>(`/api/v1/workflows/${encodeURIComponent(id)}/cancel`, { method: "POST" })
export const createReleaseBlock = (input: { candidate_id: string; scope: "native_release" | "pack_release"; reason: string; retention_days?: 30 | 90 }) => requestJSON<APIReleaseBlock>("/api/v1/blocklist", { method: "POST", body: JSON.stringify(input) })
export const deleteReleaseBlock = (id: string) => requestJSON<void>(`/api/v1/blocklist/${encodeURIComponent(id)}`, { method: "DELETE" })
export const createAdoptionBatch = (input: { source_root: string; root_id: string; quality_profile_id: string; monitoring_enabled: boolean; search_immediately: boolean }) => requestJSON<APIAdoptionBatch>("/api/v1/adoption", { method: "POST", body: JSON.stringify(input) })
export const reviewAdoptionItem = (batchID: string, itemID: string, input: { review_state: "approved" | "rejected"; media_id?: string; root_id?: string; quality_profile_id?: string; proposed_relative?: string; variant?: string; monitoring_enabled?: boolean; search_immediately?: boolean }) => requestJSON<APIAdoptionBatch>(`/api/v1/adoption/${encodeURIComponent(batchID)}/items/${encodeURIComponent(itemID)}`, { method: "PATCH", body: JSON.stringify(input) })
export const approveAdoptionBatch = (id: string) => requestJSON<APIAdoptionBatch>(`/api/v1/adoption/${encodeURIComponent(id)}/approve`, { method: "POST" })
export const executeAdoptionBatch = (id: string, confirmation: string, adoptedReplacementConfirmation = "") => requestJSON<APIAdoptionBatch>(`/api/v1/adoption/${encodeURIComponent(id)}/execute`, { method: "POST", body: JSON.stringify({ confirmation, adopted_replacement_confirmation: adoptedReplacementConfirmation }) })
export const previewCollection = (media_ids: string[]) => requestJSON<APIMedia[]>("/api/v1/collections/preview", { method: "POST", body: JSON.stringify({ media_ids }) })
export const createCollection = (input: { name: string; description: string; media_ids: string[] }) => requestJSON<APICollection>("/api/v1/collections", { method: "POST", body: JSON.stringify(input) })
export const deleteCollection = (id: string) => requestJSON<void>(`/api/v1/collections/${encodeURIComponent(id)}`, { method: "DELETE" })
export const createNotificationDestination = (input: { name: string; endpoint: string; allow_http: boolean; enabled: boolean; events: string[]; secret_ref?: string }) => requestJSON<APINotificationDestination>("/api/v1/settings/notifications", { method: "POST", body: JSON.stringify(input) })
export const setNotificationDestinationEnabled = (id: string, enabled: boolean) => requestJSON<{ id: string; enabled: boolean }>(`/api/v1/settings/notifications/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify({ enabled }) })
export const createImportList = (input: { name: string; provider: "imdb_export"; enabled: boolean; movie_root_id?: string; movie_quality_profile_id?: string }) => requestJSON<APIImportList>("/api/v1/import-lists", { method: "POST", body: JSON.stringify(input) })
export type MDBListInput = { name: string; enabled: boolean; movie_root_id: string; movie_quality_profile_id: string; series_root_id: string; series_quality_profile_id: string }
export const createMDBList = (input: MDBListInput & { url: string }) => requestJSON<APIImportList>("/api/v1/import-lists", { method: "POST", body: JSON.stringify({ ...input, provider: "mdblist" }) })
export const updateImportList = (id: string, input: MDBListInput) => requestJSON<APIImportList>(`/api/v1/import-lists/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(input) })
export const deleteImportList = (id: string) => requestJSON<unknown>(`/api/v1/import-lists/${encodeURIComponent(id)}`, { method: "DELETE" })
export const syncImportList = (id: string) => requestJSON<{ queued: boolean; already_waiting: boolean }>(`/api/v1/import-lists/${encodeURIComponent(id)}/sync`, { method: "POST" })
export const loadImportListEntries = async (id: string, signal?: AbortSignal) => await requestJSON<APIImportListEntry[] | null>(`/api/v1/import-lists/${encodeURIComponent(id)}/entries`, { signal }) ?? []
export const uploadImportListSnapshot = (id: string, file: File) => requestJSON<APIImportListSnapshot>(`/api/v1/import-lists/${encodeURIComponent(id)}/snapshots`, { method: "POST", headers: { "Content-Type": "text/csv" }, body: file })
export const createBackup = () => requestJSON<APIBackupRecord>("/api/v1/backups", { method: "POST" })
export const retryBackupOffsite = (id: string) => requestJSON<{ id: string; state: string }>(`/api/v1/backups/${encodeURIComponent(id)}/offsite`, { method: "POST" })
export const backupDownloadHref = (id: string) => `/api/v1/backups/${encodeURIComponent(id)}/download`
export const uploadProwlarrBackup = (file: File) => requestJSON<APIProwlarrImport>("/api/v1/imports/prowlarr", { method: "POST", headers: { "Content-Type": "application/zip" }, body: file })
export const approveProwlarrImport = (id: string, candidates: Array<{ id: string; secret_ref: string }>) => requestJSON<APIProwlarrImport>(`/api/v1/imports/prowlarr/${encodeURIComponent(id)}/approve`, { method: "POST", body: JSON.stringify({ candidates }) })

export type APIIndexerAllowance = { limit: number; used: number; remaining: number; blocked: boolean; retry_at?: string }
export type APIIndexerCounter = { maximum: number; count_maximum?: number; used?: number; observed_at?: string; maximum_observed_at: string }
export type APIIndexerUsage = {
  id: string; name: string; kind: string; enabled: boolean; commissioned: boolean
  budget: { query_limit: number; grab_limit: number; background_query_limit: number; minimum_interval_ms: number; page_limit?: number; window_seconds: number; source: string }
  usage: { queries_used: number; queries_remaining: number; background_queries_remaining: number; grabs_used: number; grabs_remaining: number; oldest_reservation_at?: string }
  pacing: { last_outcome?: string; last_outcome_at?: string; consecutive_failures: number; next_allowed_at?: string; cooldown_until?: string }
  effective_budget?: { queries: APIIndexerAllowance; grabs: APIIndexerAllowance; background_queries: APIIndexerAllowance }
  provider_counters?: { queries?: APIIndexerCounter; grabs?: APIIndexerCounter }
  search_outcomes_24h?: Array<{ state: string; detail?: string; count: number }>
  /** Downloads with a final outcome in the last 30 days; verified ones passed every check. */
  downloads_30d?: { finished: number; verified: number }
  /** The newest-uploads reader; absent until the indexer's list has been read once. last_outcome is "ok", "deferred" or a failure code. */
  new_uploads?: { last_read_at?: string; next_read_at?: string; last_outcome?: string; matches_24h: number; reads?: number; gap_reads?: number }
}
export type APIOutboxTiming = {
  event_type: string; events: number; retried: number; attempts: number
  planned_p50_ms: number; planned_p90_ms: number; ready_wait_p50_ms: number; ready_wait_p90_ms: number
  active_p50_ms: number; active_p90_ms: number; retry_p50_ms: number; retry_p90_ms: number
  ready_wait_total_ms: number; active_total_ms: number
}
export type APIQueueSnapshot = {
  background_tasks_enabled?: boolean
  timing_started_at?: string; legacy_pending?: number; timings_last_24h?: APIOutboxTiming[]
  checked_at: string; due: number; scheduled: number; leased: number; retrying: number
  completed_last_10m: number; completed_last_hour: number
  by_type: Array<{ event_type: string; due: number; scheduled: number; leased: number; retrying: number; oldest_due_at?: string; next_scheduled_at?: string }>
}
export type APIWorkflowCandidate = {
  id: string; title: string; indexer_id: string; indexer_name: string; indexer_kind: string; size_bytes?: number
  published_at?: string; first_observed_at?: string; last_observed_at?: string; observation_count?: number
  attempted?: boolean; selected?: boolean
  decision?: { verdict: string; score?: number; reasons?: unknown; decided_at?: string; decision_explanation?: APIDecisionExplanation }
  exclusion?: { reason: string; failure_kind?: string; created_at: string }
}
export type APIRepair = { id: string; altmount_file_path: string; media_id?: string; title: string; variant: string; repair_workflow_id?: string; broken_release_title: string; reason: string; state: string; detail: string; created_at: string; resolved_at?: string }

export const loadIndexers = async (signal?: AbortSignal) => await requestJSON<APIIndexerUsage[] | null>("/api/v1/indexers", { signal }) ?? []
export const loadQueue = (signal?: AbortSignal) => requestJSON<APIQueueSnapshot>("/api/v1/system/queue", { signal })
export const loadWorkflowCandidates = async (id: string, signal?: AbortSignal) => await requestJSON<APIWorkflowCandidate[] | null>(`/api/v1/workflows/${encodeURIComponent(id)}/candidates?limit=100`, { signal }) ?? []
export const loadRepairs = async (signal?: AbortSignal) => await requestJSON<APIRepair[] | null>("/api/v1/repairs", { signal }) ?? []
export type APIReplacementResult = { outcome: "opened" | "attached" | "already_open" | "needs_attention" }
export const requestFileReplacement = (file: Pick<APIManagedFile, "id" | "source_relative">) => requestJSON<APIReplacementResult>("/api/v1/repairs", {
  method: "POST", body: JSON.stringify({ file_id: file.id, altmount_file_path: file.source_relative }),
})
export const updateIndexer = (id: string, patch: { name?: string; enabled?: boolean; query_limit?: number; grab_limit?: number; minimum_interval_ms?: number; page_limit?: number }) =>
  requestJSON<unknown>(`/api/v1/settings/integrations/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(patch) })
export const updateLibraryRoot = (id: string, patch: { name?: string; is_default?: boolean; enabled?: boolean }) =>
  requestJSON<APILibraryRoot>(`/api/v1/settings/library-roots/${encodeURIComponent(id)}`, { method: "PATCH", body: JSON.stringify(patch) })

/**
 * Sends one action exactly as the server described it in available_actions.
 * Only workflow routes are accepted, so a malformed read model cannot make the
 * UI call an arbitrary path.
 */
export async function runWorkflowAction(action: APIWorkflowAction, extraBody?: Record<string, unknown>): Promise<unknown> {
  if (!/^\/api\/v1\/workflows\/[0-9a-f-]{36}\/[a-z-]+(\/[a-z-]+)?$/i.test(action.path)) throw new Error(`Ukendt handling: ${action.path}`)
  const body = { ...(action.body ?? {}), ...(extraBody ?? {}) }
  return await requestJSON<unknown>(action.path, { method: action.method, body: Object.keys(body).length ? JSON.stringify(body) : undefined })
}

export const loadWorkflowsByState = async ({ state, active, limit, offset, signal }: { state: string; active: boolean; limit: number; offset: number; signal?: AbortSignal }) =>
  await requestJSON<APIWorkflow[] | null>(`/api/v1/workflows?state=${encodeURIComponent(state)}&active=${active}&limit=${limit}&offset=${offset}`, { signal }) ?? []

export type CatalogTitle = { name: string; poster: string; year: string }
export type CatalogRow = { id: string; library: string; name: string; title_count: number; titles: CatalogTitle[]; failing?: boolean }
export type CatalogProfile = {
  profile: string; snapshot_at: string; last_attempt: string; outcome: string; next_night?: string
  running: boolean; mdblist: boolean; log: string[]; shrunk: Record<string, string>
  /** No TMDB key is known, so no catalog can be built. */
  missing_tmdb: boolean
  rows: CatalogRow[]
}
export const loadCatalogs = (signal?: AbortSignal) => requestJSON<CatalogProfile[]>("/api/v1/system/catalogs?summary=true", { signal })
export const loadCatalogRow = (profile: string, id: string, signal?: AbortSignal) => requestJSON<CatalogRow>(`/api/v1/system/catalogs/${encodeURIComponent(profile)}/rows/${encodeURIComponent(id)}`, { signal })
export const buildCatalog = (profile: string) => requestJSON<{ profile: string }>(`/api/v1/system/catalogs/${encodeURIComponent(profile)}/refresh`, { method: "POST" })

export type APISupportCategory = "danish_audio" | "danish_subtitles" | "stutters" | "wrong_title" | "poor_quality" | "wrong_language" | "wont_start" | "other"
export type APISupportAction = {
  id: string; kind: string; status: string; release?: string; release_key?: string; scope_key?: string; scope_kind?: string
  scope_imdb?: string; scope_title?: string; detail?: string; undo_key?: string; created_at: string; undone_at?: string
}
export type APISupportTicket = {
  id: string; viewer: string; profile: string; title: string; imdb?: string; kind?: string; season?: number; episode?: number
  category: APISupportCategory; message: string; telemetry: Record<string, unknown>; actions?: APISupportAction[]; status: "open" | "resolved"; reply: string
  created_at: string; resolved_at?: string
}
export const loadSupportTickets = (status: "" | "open" | "resolved", signal?: AbortSignal) =>
  requestJSON<APISupportTicket[]>(`/api/v1/support/tickets${status ? `?status=${status}` : ""}`, { signal })
export const resolveSupportTicket = (id: string, reply: string) =>
  requestJSON<APISupportTicket>(`/api/v1/support/tickets/${encodeURIComponent(id)}/resolve`, { method: "POST", body: JSON.stringify({ reply }) })
export const undoSupportAction = (id: string, actionID: string) =>
  requestJSON<APISupportTicket>(`/api/v1/support/tickets/${encodeURIComponent(id)}/actions/${encodeURIComponent(actionID)}/undo`, { method: "POST" })

export type APIModules = { plex_library: boolean }
export const loadModules = (signal?: AbortSignal) => requestJSON<APIModules>("/api/v1/settings/modules", { signal })
export const saveModules = (modules: APIModules) => requestJSON<APIModules>("/api/v1/settings/modules", { method: "PATCH", body: JSON.stringify(modules) })

export type APIMissingTitle = { imdb: string; name: string; kind?: "movie" | "series"; season?: number; episode?: number; reason: string }
/** When a profile's next night run happens and how much it has to do; read-only, it never moves the schedule. */
export type APINextPremeasure = {
  /** Next run in Europe/Copenhagen, RFC3339. */
  at: string
  /** Wall-clock time in Denmark, e.g. "02:30". */
  time: string
  /** The coming night, later the same Danish day, or tomorrow. */
  day: "tonight" | "today" | "tomorrow"
  /** Titles still without a ready upload; absent until a night run has counted the catalog. */
  waiting?: number
  /** How many of those are on Min liste or in a series someone is watching. */
  waiting_personal?: number
  /** True while the Playback Shield holds a run that is already due. */
  deferred_by_shield: boolean
  /** How many are watching while the run is held. */
  deferred_streams?: number
}
/** What the last night run did: ready now, skipped by the Playback Shield, failed and when it finished. */
export type APILastRun = {
  ready: number
  shield_skipped: number
  failed: number
  running: boolean
  finished?: string
}
export type APISelection = {
  samples: number; explore_limit: number; attempts: number; grabs: number; unknown_cost: number; covered: number
  open_attempts: number; open_grabs: number; open_unknown: number
  compared: number; correct: number; explored: number; found: number
  indexers?: Array<{ name: string; claims: number; confirmed: number }>
  history?: Array<{ at: string; covered: number; total: number; opened: number; ready: number }>
  recent?: Array<{
    at: string; title: string; covered?: boolean; on_open?: boolean; reason?: string
    skipped?: Array<{ release: string; reason: string }>
    attempts?: Array<{
      release: string; indexer: string; result: string; grab?: boolean; unknown_cost?: boolean; explored?: boolean
      comparison?: { previous: string; proposed: string; chance: number; control?: boolean }
      forecast?: { audio: number; readable: number; compatible: number; matches: number; reason: string }
    }>
  }>
}
export type APIReadiness = {
  selection?: APISelection
  profile: string
  /** The global Playback Shield state (same on every profile). */
  shield?: { enabled: boolean; active: boolean; live_streams: number }
  premeasure?: {
    started: string; finished?: string; running: boolean; total: number; covered: number; from_library: number; missing: number; covered_tonight: number
    first_screen: { films: number; covered: number }
    personal?: { films: number; covered: number }
    missing_reasons: Array<{ reason: string; count: number }>
    missing_titles: APIMissingTitle[]
  }
  /** Compact summary of the last night run; absent until one has been recorded. */
  last_run?: APILastRun
  searches: Array<{ title: string; episode?: string; at: string; providers: Array<{ name: string; status: string; found: number; listed: number }> }>
  /** The profile's own configured night time as the next run, read-only. Absent when it has none. */
  next_premeasure?: APINextPremeasure
}
export const loadReadiness = (signal?: AbortSignal) => requestJSON<APIReadiness[]>("/api/v1/system/streaming", { signal })

export type APIPremeasureRetryResult = {
  imdb: string; name?: string; kind: "movie" | "series"; season?: number; episode?: number
  outcome: "library" | "ready" | "covered" | "missing" | string; reason: string; release?: string; limited?: boolean
}
export const retryPremeasure = (input: { profile: string; imdb: string; kind?: "movie" | "series"; season?: number; episode?: number }) =>
  requestJSON<APIPremeasureRetryResult>("/api/v1/system/streaming/premeasure", { method: "POST", body: JSON.stringify(input) })

/** Result of asking the addon to prepare tonight's airing watchlist episodes now. */
export type APIPremeasureTonightResult = {
  status: "queued" | "already_ready" | "waiting_for_shield" | "rate_limited" | string
  queued: number
}
export const premeasureTonight = () =>
  requestJSON<APIPremeasureTonightResult>("/api/v1/system/streaming/premeasure/tonight", { method: "POST" })

export type MeasurementInsights = {
  indexers: Array<{ integration_id: string; name: string; measured: number; danish_audio: number; danish_subtitles: number }>
  hints: Array<{ hint: string; measured: number; danish_audio: number; danish_subtitles: number }>
  groups: Array<{ name: string; measured: number; danish_audio: number }>
  reliability_groups?: Array<{ name: string; measured: number; unreadable: number; rank: number }>
}
export const loadMeasurementInsights = (signal?: AbortSignal) => requestJSON<MeasurementInsights>("/api/v1/system/streaming/insights", { signal })

export type APIIndexerROIVerdict = "giver_meget" | "giver_lidt" | "bruger_kun_forespoergsler" | "ingen_data"
export type APIIndexerROIRow = {
  integration_id: string; name: string; kind: string; enabled: boolean
  ambiguous_name: boolean
  verdict: APIIndexerROIVerdict
  searches_30d: number
  api_limit: { used: number; limit: number; window_seconds: number; from_indexer: boolean }
  finished_uploads_30d: number; measured_30d: number; danish_audio_30d: number
  missing_articles_30d: number; start_failures_30d: number
}
export type APIIndexerROI = { window_days: number; indexers: APIIndexerROIRow[] }
export const loadIndexerROI = (signal?: AbortSignal) => requestJSON<APIIndexerROI>("/api/v1/system/streaming/indexer-roi", { signal })

export type APILogEntry = { time: string; level: "DEBUG" | "INFO" | "WARN" | "ERROR"; message: string }
export const loadSystemLogs = (level: string, q: string, signal?: AbortSignal) =>
  requestJSON<APILogEntry[]>(`/api/v1/system/logs?${new URLSearchParams({ level, q, limit: "300" })}`, { signal })
export type APIHost = {
  at: string; cpus: number; cpu_percent?: number; load1: number; load5: number; mem_total_bytes: number; mem_available_bytes: number
  disks: Array<{ label: string; path: string; total_bytes: number; free_bytes: number }>
  net_rx_bytes: number; net_tx_bytes: number; uptime_hours: number
}
export const loadHost = (signal?: AbortSignal) => requestJSON<APIHost>("/api/v1/system/host", { signal })

export type CatalogLint = { errors: string[]; warnings: string[]; rows: number }
export type CatalogLintRow = { id: string; name: string; library: string }
export type CatalogLintWarning = {
  code: string; rows: CatalogLintRow[]; count?: number; limit?: number; percent?: number; age_limit?: number; titles?: string[]
}
export type CatalogLintReport = { errors: string[]; warnings: CatalogLintWarning[]; rows: number }
export type CatalogStudio = { profile: string; config: CatalogConfigDoc; follows_builtin: boolean; running?: boolean; versions: Array<{ id: string; note: string; created_at: string }> }
export type CatalogConfigRow = { id?: string; name: string; enabled?: boolean; home?: boolean; [key: string]: unknown }
export type CatalogConfigLibrary = { id: string; name: string; type: "movie" | "series"; teen?: boolean; rows: CatalogConfigRow[]; [key: string]: unknown }
export type CatalogConfigDoc = { libraries: CatalogConfigLibrary[]; [key: string]: unknown }
export const loadCatalogStudio = (profile: string, signal?: AbortSignal) => requestJSON<CatalogStudio>(`/api/v1/system/catalogs/${profile}/config`, { signal })
export const checkCatalogStudio = (profile: string, config: CatalogConfigDoc) =>
  requestJSON<{ lint: CatalogLint }>(`/api/v1/system/catalogs/${profile}/config/check`, { method: "POST", body: JSON.stringify({ config }) })
export const lintCatalogStudio = (profile: string, config: CatalogConfigDoc) =>
  requestJSON<{ lint: CatalogLintReport }>(`/api/v1/system/catalogs/${profile}/lint`, { method: "POST", body: JSON.stringify({ config }) })
export type CatalogRowPreview = { id: string; name: string; title_count: number; titles: CatalogTitle[] }
export const previewCatalogRow = (profile: string, config: CatalogConfigDoc, rowID: string, signal?: AbortSignal) =>
  requestJSON<CatalogRowPreview>(`/api/v1/system/catalogs/${profile}/preview`, { method: "POST", body: JSON.stringify({ config, row_id: rowID }), signal })
export const saveCatalogStudio = (profile: string, config: CatalogConfigDoc, note: string) =>
  requestJSON<{ lint: CatalogLint }>(`/api/v1/system/catalogs/${profile}/config`, { method: "PUT", body: JSON.stringify({ config, note }) })
export const restoreBuiltinCatalog = (profile: string) => requestJSON<{ lint: CatalogLint }>(`/api/v1/system/catalogs/${profile}/config/builtin`, { method: "POST" })
export const restoreCatalogVersion = (profile: string, id: string) =>
  requestJSON<{ lint: CatalogLint }>(`/api/v1/system/catalogs/${profile}/versions/${encodeURIComponent(id)}/restore`, { method: "POST" })

export type NuvioTile = { id: string; title: string; cover?: string; emoji?: string; logo?: string; hero?: string; own_cover: boolean; own_logo: boolean; rows: number }
export type NuvioCollection = { id: string; title: string; folders: NuvioTile[] }
export const loadNuvioCollections = (profile: string, signal?: AbortSignal) => requestJSON<NuvioCollection[]>(`/api/v1/system/nuvio-collections/${profile}`, { signal })
export const uploadTileArt = (profile: string, tile: string, kind: "cover" | "logo", file: Blob) =>
  requestJSON<void>(`/api/v1/system/nuvio-collections/${profile}/tiles/${encodeURIComponent(tile)}/${kind}`, { method: "PUT", body: file, headers: { "Content-Type": kind === "cover" ? "image/jpeg" : "image/png" } })
export const removeTileArt = (profile: string, tile: string, kind: "cover" | "logo") =>
  requestJSON<void>(`/api/v1/system/nuvio-collections/${profile}/tiles/${encodeURIComponent(tile)}/${kind}`, { method: "DELETE" })
export const setTileHero = (profile: string, tile: string, hero: string) =>
  requestJSON<void>(`/api/v1/system/nuvio-collections/${profile}/tiles/${encodeURIComponent(tile)}/hero`, { method: "PUT", body: JSON.stringify({ hero }) })

export type NuvioSyncRun = { mode: "check" | "apply"; requested_at?: string; finished_at: string; ok: boolean; summary: string; output: string[] }
export type NuvioSyncStatus = { available: boolean; pending?: { mode: "check" | "apply"; requested_at: string }; last?: NuvioSyncRun }
export const loadNuvioSync = (signal?: AbortSignal) => requestJSON<NuvioSyncStatus>("/api/v1/system/nuvio-profiles", { signal })
export const requestNuvioSync = (mode: "check" | "apply") => requestJSON<{ mode: string }>("/api/v1/system/nuvio-profiles", { method: "POST", body: JSON.stringify({ mode }) })
export const rotateStremioViewer = (name: string) => requestJSON<APIStremioViewer>(`/api/v1/settings/stremio/viewers/${encodeURIComponent(name)}/rotate`, { method: "POST" })

export type APITaskType = { event_type: string; pending: number; due: number; retrying: number; completed: number; highest_attempts: number; oldest_due_at?: string; latest_at?: string }
export const loadSystemTasks = (signal?: AbortSignal) => requestJSON<{ event_types: APITaskType[] | null }>("/api/v1/system/tasks", { signal })
export type APIBackgroundLane = { id: string; pausable: boolean; paused: boolean }
export const loadBackgroundLanes = (signal?: AbortSignal) => requestJSON<APIBackgroundLane[]>("/api/v1/system/lanes", { signal })
export const setBackgroundLanePaused = (lane: string, paused: boolean) => requestJSON<APIBackgroundLane>(`/api/v1/system/lanes/${encodeURIComponent(lane)}`, { method: "PATCH", body: JSON.stringify({ paused }) })
export const loadManagedFiles = (offset: number, signal?: AbortSignal) => requestPage<APIManagedFile>(`/api/v1/files?limit=100&offset=${offset}`, 100, offset, signal)
export type APIWanted = { workflow_id: string; media_id: string; media_kind: string; title: string; year?: number; variant?: string; gap: string; current_state: string; target_profile?: string; attention_detail?: string; owner_action_required?: boolean; updated_at: string }
export const loadWanted = (offset: number, signal?: AbortSignal) => requestPage<APIWanted>(`/api/v1/wanted?limit=100&offset=${offset}`, 100, offset, signal)
export const archiveMedia = (id: string) => requestJSON<unknown>(`/api/v1/media/${encodeURIComponent(id)}/archive`, { method: "POST" })
export const unarchiveMedia = (id: string) => requestJSON<unknown>(`/api/v1/media/${encodeURIComponent(id)}/unarchive`, { method: "POST" })

export type APIReleaseBan = { key: string; release: string; reason: string; created_at: string; scope?: { kind?: string; imdb?: string; title?: string } }
export const loadReleaseBans = (signal?: AbortSignal) => requestJSON<APIReleaseBan[]>("/api/v1/streaming/release-bans", { signal })
export const banRelease = (release: string, reason: string) => requestJSON<APIReleaseBan>("/api/v1/streaming/release-bans", { method: "POST", body: JSON.stringify({ release, reason }) })
export const unbanRelease = (key: string) => requestJSON<void>(`/api/v1/streaming/release-bans/${encodeURIComponent(key)}`, { method: "DELETE" })

export type APIStreamingSettings = { playback_shield: boolean; profiles: Record<string, { measure_on_open: boolean; premeasure_at: string }>; saved: boolean }
export const loadStreamingSettings = (signal?: AbortSignal) => requestJSON<APIStreamingSettings>("/api/v1/settings/streaming", { signal })
export const saveStreamingSettings = (settings: Omit<APIStreamingSettings, "saved">) => requestJSON<APIStreamingSettings>("/api/v1/settings/streaming", { method: "PUT", body: JSON.stringify(settings) })
