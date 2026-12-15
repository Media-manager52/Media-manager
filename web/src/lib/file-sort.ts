import type { APIManagedFile } from "@/api/client"

export type FileSort = "name" | "size" | "date"
export type SortDirection = "asc" | "desc"

/** The date a file is sorted and shown by: source modification date, else when it was verified. */
export function fileDate(file: APIManagedFile): string {
  return file.source_modified_at ?? file.verified_at ?? ""
}

/** Sum of the known source sizes for the shown files. */
export function totalSizeBytes(files: APIManagedFile[]): number {
  return files.reduce((sum, file) => sum + (file.source_size_bytes ?? 0), 0)
}

function dateTime(file: APIManagedFile): number | undefined {
  const value = fileDate(file)
  if (!value) return undefined
  const time = new Date(value).getTime()
  return Number.isNaN(time) ? undefined : time
}

/** Sorts a copy of `files`; files without a size or date always go last. */
export function sortFiles(files: APIManagedFile[], sort: FileSort, direction: SortDirection): APIManagedFile[] {
  const sign = direction === "asc" ? 1 : -1
  const compare = (a: APIManagedFile, b: APIManagedFile): number => {
    if (sort === "name") {
      return sign * (a.title.localeCompare(b.title, "da", { sensitivity: "base" }) || (a.year ?? 0) - (b.year ?? 0) || a.destination_relative.localeCompare(b.destination_relative, "da"))
    }
    const av = sort === "size" ? a.source_size_bytes : dateTime(a)
    const bv = sort === "size" ? b.source_size_bytes : dateTime(b)
    if (av === undefined || bv === undefined) return av === bv ? 0 : av === undefined ? 1 : -1
    return sign * (av - bv)
  }
  return [...files].sort((a, b) => compare(a, b) || a.id.localeCompare(b.id))
}
