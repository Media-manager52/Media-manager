import type { APILibraryFolderCount, APILibraryParams, APIMediaStatus } from "@/api/client"

export type LibraryKind = "alle" | "film" | "serier"
export type LibrarySort = "titel" | "senest-tilfoejet" | "aar-nyeste" | "aar-aeldste"
export type LibraryStatus = "alle" | "mangler" | "handling" | "ikke-hentet"

export const librarySorts: LibrarySort[] = ["titel", "senest-tilfoejet", "aar-nyeste", "aar-aeldste"]
export const libraryStatuses: LibraryStatus[] = ["alle", "mangler", "handling", "ikke-hentet"]

/** The API's kind code; the page's own URL keeps the Danish words. */
export function libraryKindParam(kind: LibraryKind): APILibraryParams["kind"] {
  return kind === "film" ? "movie" : kind === "serier" ? "series" : undefined
}

export function libraryStatusParam(status: LibraryStatus): APILibraryParams["status"] {
  if (status === "mangler") return "missing"
  if (status === "handling") return "attention"
  if (status === "ikke-hentet") return "not_fetched"
  return undefined
}

export function librarySortParam(sort: LibrarySort): NonNullable<APILibraryParams["sort"]> {
  if (sort === "senest-tilfoejet") return "added"
  if (sort === "aar-nyeste") return "year_desc"
  if (sort === "aar-aeldste") return "year_asc"
  return "title"
}

/**
 * The library folders of the chosen kind that hold at least one title, in the
 * order the folders are set up, with how many titles each holds.
 */
export function libraryFolders(
  roots: Array<{ id: string; name: string; media_kind: "movie" | "series" }>,
  kind: LibraryKind,
  counts: APILibraryFolderCount[],
): Array<{ id: string; name: string; count: number }> {
  const byRoot = new Map(counts.map((entry) => [entry.root_id, entry.count]))
  return roots
    .filter((root) => kind === "alle" || (kind === "film" ? root.media_kind === "movie" : root.media_kind === "series"))
    .filter((root) => (byRoot.get(root.id) ?? 0) > 0)
    .map((root) => ({ id: root.id, name: root.name, count: byRoot.get(root.id)! }))
}

/** The status shown under a poster; a title that is complete in Plex shows none. */
export function tileStatus(entry?: APIMediaStatus, kind?: "movie" | "series"): { tone: "warn" | "info" | "neutral"; text: string } | null {
  if (!entry) return null
  if (entry.attention) return { tone: "warn", text: "Kræver handling" }
  if (entry.missing > 0) return { tone: "info", text: kind === "series" && entry.in_plex ? "Mangler afsnit" : "Mangler" }
  if (!entry.in_plex) return { tone: "neutral", text: "Ikke hentet" }
  return null
}

/** Whether a URL value is one of the library page's Danish status words. */
export function isLibraryStatus(value: string): value is LibraryStatus {
  return (libraryStatuses as string[]).includes(value)
}
