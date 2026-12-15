/** A row list being reordered before saving; `initial` is the saved order. */
export type ReorderState<T> = { initial: T[]; rows: T[] }

export type ReorderAction =
  | { type: "up"; index: number }
  | { type: "down"; index: number }
  | { type: "move"; from: number; to: number }
  | { type: "cancel" }

export function initialReorderState<T>(rows: T[]): ReorderState<T> {
  return { initial: rows, rows }
}

/** Returns a copy with one row moved, or the same list when the move is a no-op. */
export function moveRow<T>(rows: T[], from: number, to: number): T[] {
  if (from < 0 || from >= rows.length || to < 0 || to >= rows.length || from === to) return rows
  const next = [...rows]
  const [row] = next.splice(from, 1)
  next.splice(to, 0, row)
  return next
}

/** Reorders a draft row list; cancel puts the saved order back. */
export function reorderReducer<T>(state: ReorderState<T>, action: ReorderAction): ReorderState<T> {
  switch (action.type) {
    case "up": {
      const rows = moveRow(state.rows, action.index, action.index - 1)
      return rows === state.rows ? state : { ...state, rows }
    }
    case "down": {
      const rows = moveRow(state.rows, action.index, action.index + 1)
      return rows === state.rows ? state : { ...state, rows }
    }
    case "move": {
      const rows = moveRow(state.rows, action.from, action.to)
      return rows === state.rows ? state : { ...state, rows }
    }
    case "cancel":
      return state.rows === state.initial ? state : { ...state, rows: state.initial }
  }
}

export function reorderDirty<T>(state: ReorderState<T>): boolean {
  return state.rows !== state.initial && state.rows.some((row, index) => row !== state.initial[index])
}
