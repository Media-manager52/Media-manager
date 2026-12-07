/**
 * After a new version is deployed, a tab that is still open asks for page
 * files of the old version, which no longer exist. The page then reloads once
 * to get the new version instead of showing an error. A second failure within
 * a minute is a real error and is shown.
 */
const key = "mm-stale-build-reload"
const window_ms = 60_000

export function isStaleBuildError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : typeof error === "string" ? error : ""
  return /dynamically imported module|Importing a module script failed|Failed to fetch dynamically|error loading dynamically/i.test(message)
}

export function reloadForNewBuild(
  storage: Pick<Storage, "getItem" | "setItem"> | undefined,
  reload: () => void,
  now: number = Date.now(),
): boolean {
  try {
    const saved = storage?.getItem(key)
    const last = saved ? Number(saved) : Number.NaN
    if (Number.isFinite(last) && now - last >= 0 && now - last < window_ms) return false
    storage?.setItem(key, String(now))
  } catch {
    // Storage blocked: still reload once; the browser keeps no loop state.
  }
  reload()
  return true
}

export function installStaleBuildReload(target: Window = window): void {
  target.addEventListener("vite:preloadError", (event) => {
    if (reloadForNewBuild(safeSession(target), () => target.location.reload())) event.preventDefault()
  })
}

export function safeSession(target: Window = window): Storage | undefined {
  try {
    return target.sessionStorage
  } catch {
    return undefined
  }
}
