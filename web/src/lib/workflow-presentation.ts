import { attentionHeadlineText, retryPlanText } from "@/i18n"

/**
 * Plain-language presentation of persisted workflow state. The backend owns
 * the durable state machine; these helpers only describe it. Nothing here
 * invents progress: the stepper position comes from the persisted state, and
 * unknown states render at the start rather than further along.
 */

const stepByState: Record<string, number> = {
  searching: 0,
  candidate_selected: 1,
  submitting: 2,
  // "queued" is the persisted state for the whole time AltMount holds the
  // job (accepted, downloading, repairing), so it is the Download step.
  queued: 3,
  downloading: 3,
  streaming_ready: 3,
  import_complete: 4,
  verifying: 5,
  publishing: 6,
  plex_scanning: 6,
  plex_confirmed: 7,
}

/**
 * Index of the current step (0-7), or -1 when the state is not an acquisition
 * step (waiting, monitored, held, attention). `complete` is true only for exact
 * Plex confirmation.
 */
export function workflowStep(state: string): { current: number; complete: boolean } {
  const current = stepByState[state] ?? -1
  return { current, complete: state === "plex_confirmed" }
}

/**
 * A short owner-facing headline for an attention code. The persisted detail is
 * always shown next to it; this only names the kind of problem.
 */
export const attentionHeadline = attentionHeadlineText

/**
 * When Media Manager will try again on its own, in words. Only persisted
 * schedule facts are used; with none, it says so plainly.
 */
export const retryPlan = retryPlanText
