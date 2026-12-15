import type { APIMissingTitle, APIReadiness } from "@/api/client"
import type { Tone } from "@/lib/tone"

/** One plain Danish explanation from the backend readiness mapping. */
export type ReadinessExplanation = {
  state: string
  sentence: string
  severity: Tone
}

/** A missing premeasure title with the explanation the Klargøring page shows. */
export type ExplainedMissingTitle = APIMissingTitle & { explanation?: ReadinessExplanation }

type TitleIdentity = { kind: string; title: string; imdb?: string }

/**
 * Finds the readiness explanation for one title in the readiness payload.
 * The backend maps the state to the sentence; this only matches the title.
 */
export function readinessExplanationForTitle(readiness: APIReadiness[] | undefined, title: TitleIdentity): ReadinessExplanation | undefined {
  if (!readiness) return undefined
  const imdb = title.imdb?.trim().toLowerCase()
  const name = title.title.trim().toLowerCase()
  for (const status of readiness) {
    const missing = (status.premeasure?.missing_titles ?? []) as ExplainedMissingTitle[]
    for (const entry of missing) {
      if (!entry.explanation) continue
      if (imdb && entry.imdb?.toLowerCase() === imdb) return entry.explanation
    }
  }
  for (const status of readiness) {
    const missing = (status.premeasure?.missing_titles ?? []) as ExplainedMissingTitle[]
    for (const entry of missing) {
      if (!entry.explanation) continue
      const kind = entry.kind ?? "movie"
      if (kind !== title.kind) continue
      if (entry.name.trim().toLowerCase() !== name) continue
      // If both sides know the IMDb ID and they differ, the title match alone is not enough.
      if (imdb && entry.imdb && entry.imdb.toLowerCase() !== imdb) continue
      return entry.explanation
    }
  }
  return undefined
}
