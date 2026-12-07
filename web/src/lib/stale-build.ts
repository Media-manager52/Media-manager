/**
 * After a new version is deployed, a tab that is still open asks for page
 * files of the old version, which no longer exist. The page then reloads once
 * to get the new version instead of showing an error. A second failure within
 * a minute is a real error and is shown. Without session storage there is no
 * way to tell a second failure from the first, so the error is shown at once.
 */
const key = "mm-stale-build-reload"
const window_ms = 60_000
let reloading = false

export function isStaleBuildError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : typeof error === "string" ? error : ""
  return /dynamically imported module|Importing a module script failed|Failed to fetch dynamically|error loading dynamically/i.test(message)
}

/** Whether a reload for a new version was started by this page. */
export function staleBuildReloadPending(): boolean {
  return reloading
}

export function reloadForNewBuild(
  storage: Pick<Storage, "getItem" | "setItem"> | undefined,
  reload: () => void,
  now: number = Date.now(),
): boolean {
  if (reloading) return true
  if (!storage) return false
  try {
    const saved = storage.getItem(key)
    const last = saved ? Number(saved) : Number.NaN
    if (Number.isFinite(last) && now - last >= 0 && now - last < window_ms) return false
    storage.setItem(key, String(now))
  } catch {
    return false
  }
  reloading = true
  reload()
  return true
}

/**
 * Vite reports a failed page file before the import fails. The error is not
 * suppressed (that would turn the import into undefined); the route error
 * screen stays empty while the reload runs.
 */
export function installStaleBuildReload(target: Window = window): void {
  target.addEventListener("vite:preloadError", () => {
    reloadForNewBuild(safeSession(target), () => target.location.reload())
  })
}

export function safeSession(target: Window = window): Storage | undefined {
  try {
    return target.sessionStorage
  } catch {
    return undefined
  }
}
