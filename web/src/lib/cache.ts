import type { QueryClient } from "@tanstack/react-query"

const workflowKeys = [
  ["dashboard"],
  ["workflows"],
  ["workflow"],
  ["media"],
  ["requests"],
  ["problems"],
  ["errors"],
  ["system", "queue"],
  ["activity"],
  ["calendar"],
] as const

const mediaKeys = [
  ["dashboard"],
  ["media"],
  ["workflows"],
  ["workflow"],
  ["recycle"],
  ["problems"],
  ["activity"],
  ["calendar"],
] as const

const recycleKeys = [
  ["recycle"],
  ["dashboard"],
  ["media"],
  ["workflows"],
  ["activity"],
  ["system", "queue"],
] as const

const oldBoysKeys = [
  ["oldboys"],
  ["indexers"],
  ["health"],
  ["setup"],
  ["settings", "integrations"],
] as const

function invalidateKeys(queryClient: QueryClient, keys: readonly (readonly string[])[], refetchType?: "none") {
  return Promise.all(keys.map((queryKey) => queryClient.invalidateQueries({ queryKey, refetchType })))
}

/** Refreshes workflow, library and queue state without resetting playback, catalogs or backups. */
export const invalidateWorkflowMutation = (queryClient: QueryClient) => invalidateKeys(queryClient, workflowKeys)

/** Refreshes media, recycle and dashboard state after relocating or deleting a title. */
export const invalidateMediaMutation = (queryClient: QueryClient) => invalidateKeys(queryClient, mediaKeys)

/** The same, but each page asks again when it is opened, not now. */
export const outdateMedia = (queryClient: QueryClient) => invalidateKeys(queryClient, mediaKeys, "none")

/** Refreshes recycle, library and queue state after restoring a recycled entry. */
export const invalidateRecycleMutation = (queryClient: QueryClient) => invalidateKeys(queryClient, recycleKeys)

/** Refreshes indexer and connection state after updating OldBoys credentials. */
export const invalidateOldBoysMutation = (queryClient: QueryClient) => invalidateKeys(queryClient, oldBoysKeys)
