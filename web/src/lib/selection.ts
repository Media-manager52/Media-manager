import type { APISelection } from "@/api/client"

// Missing accounting must never turn into a zero-grab success or inflate
// the number of covered titles per 100 requests.
export function coverageYield(data: APISelection): string {
  if (data.grabs <= 0 || data.unknown_cost > 0) return "–"
  return (100 * data.covered / data.grabs).toLocaleString("da-DK", { maximumFractionDigits: 1 })
}

export function selectionShare(hits: number, total: number) {
  return total > 0 ? Math.round(hits * 100 / total) + " %" : "–"
}
