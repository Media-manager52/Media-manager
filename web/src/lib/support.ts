import type { APISupportCategory, APISupportTicket } from "@/api/client"

export const supportCategoryLabels: Record<APISupportCategory, string> = {
  danish_audio: "Mangler dansk tale",
  wrong_language: "Forkert sprog",
  danish_subtitles: "Mangler danske undertekster",
  wont_start: "Starter ikke",
  stutters: "Hakker eller stopper",
  wrong_title: "Forkert film eller afsnit",
  poor_quality: "Dårlig billedkvalitet",
  other: "Andet",
}

/** What usually fixes each kind of report, in plain Danish. */
export const supportAdvice: Record<APISupportCategory, string> = {
  danish_audio: "Udgivelsen havde ikke dansk tale. Vælg en anden udgave under titlen, eller søg en dansk udgave.",
  wrong_language: "Udgivelsen havde det forkerte sprog. Vi tjekker udgaven og skjuler den for denne titel, hvis den ikke har dansk tale.",
  danish_subtitles: "Udgivelsen havde ikke danske undertekster. Danske undertekster skal følge med udgivelsen; vælg en anden udgave.",
  wont_start: "Udgaven ville ikke starte. Denne udgave er derfor sat til at blive sprunget over for denne titel i en periode.",
  stutters: "Se hastigheden nedenfor. Er den lavere end filen kræver, så sæt personens Enhed til HD-tv eller Mobil, så mindre filer vælges.",
  wrong_title: "Udgivelsen passer ikke til titlen. Vælg en anden udgave; den forkerte bør ikke vælges igen.",
  poor_quality: "Se kvaliteten nedenfor. Sæt personens Enhed til 4K-tv, hvis tv'et kan, så større filer foretrækkes.",
  other: "Læs beskeden og detaljerne nedenfor.",
}

/** Whether the owner can undo this automatic step with one click. */
export function supportActionUndoable(action: { kind: string; status: string }): boolean {
  return action.status === "applied" && (action.kind === "ban_release" || action.kind === "fail_release")
}

const num = (value: unknown) => (typeof value === "number" && Number.isFinite(value) ? value : 0)
const str = (value: unknown) => (typeof value === "string" ? value : "")

/** The playback details worth showing, as label/value pairs. */
export function supportFacts(ticket: APISupportTicket): Array<[string, string]> {
  const t = ticket.telemetry ?? {}
  const facts: Array<[string, string]> = []
  if (str(t.release)) facts.push(["Udgivelse", str(t.release)])
  const source = [str(t.source), str(t.indexer)].filter(Boolean).join(" · ")
  if (source) facts.push(["Kilde", source])
  if (str(t.quality)) facts.push(["Kvalitet", str(t.quality)])
  if (str(t.device)) facts.push(["Afspiller", str(t.device)])
  if (num(t.ttfb_ms)) facts.push(["Opstart", `${(num(t.ttfb_ms) / 1000).toLocaleString("da-DK", { maximumFractionDigits: 1 })} s`])
  const size = num(t.size_bytes)
  const duration = num(t.duration_seconds)
  if (size && duration) facts.push(["Filen kræver", `${Math.round((size * 8) / duration / 1e6)} Mbit/s`])
  if (num(t.peak_bits_per_second)) facts.push(["Højeste hastighed", `${Math.round(num(t.peak_bits_per_second) / 1e6)} Mbit/s`])
  if (size) facts.push(["Nået", `${Math.min(100, Math.round((num(t.position_bytes) / size) * 100))} %`])
  if (str(t.failure_code)) facts.push(["Fejlkode", str(t.failure_code)])
  return facts
}

/** Whether a URL value names one of the report categories. */
export function isSupportCategory(value: string): value is APISupportCategory {
  return Object.prototype.hasOwnProperty.call(supportCategoryLabels, value)
}

/** The report categories that actually occur, in the same order every time. */
export function supportCategoriesIn(tickets: Array<Pick<APISupportTicket, "category">>): APISupportCategory[] {
  const present = new Set(tickets.map((ticket) => ticket.category))
  return (Object.keys(supportCategoryLabels) as APISupportCategory[]).filter((category) => present.has(category))
}

/** Case-insensitive search text that keeps Danish letters intact. */
function supportSearchText(value: string): string {
  return value.normalize("NFC").toLocaleLowerCase("da-DK")
}

/** Filters reports by the report text or the person's name, and by category. */
export function filterSupportTickets<T extends Pick<APISupportTicket, "message" | "viewer" | "category">>(
  tickets: T[],
  filters: { query?: string; category?: APISupportCategory | "" },
): T[] {
  const needle = supportSearchText((filters.query ?? "").trim())
  const category = filters.category ?? ""
  return tickets.filter((ticket) => {
    if (category && ticket.category !== category) return false
    if (!needle) return true
    return supportSearchText(ticket.message ?? "").includes(needle) || supportSearchText(ticket.viewer ?? "").includes(needle)
  })
}
