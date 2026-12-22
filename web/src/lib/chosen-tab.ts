import { useLayoutEffect, useRef } from "react"
import { useLocation } from "react-router"

/** Scrolls a row of tabs sideways to the chosen one: a phone only shows the first few. */
export function useChosenTab(tabCount: number) {
  const { pathname } = useLocation()
  const row = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const chosen = row.current?.querySelector('[aria-current="page"]')
    if (!row.current || !chosen) return
    const box = row.current.getBoundingClientRect()
    const tab = chosen.getBoundingClientRect()
    row.current.scrollLeft += tab.left + tab.width / 2 - (box.left + box.width / 2)
  }, [pathname, tabCount])
  return row
}
