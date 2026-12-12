import type { APIRequest } from "@/api/client"
import type { Tone } from "@/lib/tone"

export type RequestFilter = "all" | "active" | "completed" | "attention" | "movie" | "series"

const requestAttentionStates = new Set(["needs_attention", "held", "blocked", "quarantined", "transport_unknown", "not_approved", "pending", "failed"])
const requestCompletedStates = new Set(["plex_confirmed", "available"])
const requestActiveStates = new Set(["approved_in_seerr", "monitored", "waiting", "searching", "candidate_selected", "submitting", "queued", "downloading", "streaming_ready", "import_complete", "verifying", "publishing", "plex_scanning"])

export function requestLifecycleTone(lifecycle: string): Tone {
  if (lifecycle === "plex_confirmed" || lifecycle === "available") return "good"
  if (lifecycle === "failed" || lifecycle === "declined" || lifecycle === "cancelled") return "bad"
  if (requestAttentionStates.has(lifecycle)) return "warn"
  if (requestActiveStates.has(lifecycle)) return "info"
  return "neutral"
}

export function requestMatchesFilter(item: APIRequest, filter: RequestFilter): boolean {
  if (filter === "movie") return item.media_kind === "movie"
  if (filter === "series") return item.media_kind === "series"
  if (filter === "active") return requestActiveStates.has(item.lifecycle)
  if (filter === "completed") return requestCompletedStates.has(item.lifecycle)
  if (filter === "attention") return requestAttentionStates.has(item.lifecycle)
  return true
}
