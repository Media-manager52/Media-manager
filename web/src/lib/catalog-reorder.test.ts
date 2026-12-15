import { describe, expect, it } from "vitest"

import { catalogMoveLabel, catalogMoveStatus } from "@/i18n"
import { initialReorderState, moveRow, reorderDirty, reorderReducer } from "@/lib/catalog-reorder"

const rows = [{ id: "a" }, { id: "b" }, { id: "c" }]
const ids = (state: { rows: Array<{ id: string }> }) => state.rows.map((row) => row.id)

describe("the catalog row reorder reducer", () => {
  it("moves a row up and down without losing rows or touching the saved order", () => {
    const initial = initialReorderState(rows)
    const up = reorderReducer(initial, { type: "up", index: 2 })
    expect(ids(up)).toEqual(["a", "c", "b"])
    expect(ids(up)).toHaveLength(rows.length)
    expect(ids(initial)).toEqual(["a", "b", "c"])
    expect(reorderDirty(up)).toBe(true)

    const down = reorderReducer(initial, { type: "down", index: 0 })
    expect(ids(down)).toEqual(["b", "a", "c"])
  })

  it("ignores moves past either edge", () => {
    const initial = initialReorderState(rows)
    expect(reorderReducer(initial, { type: "up", index: 0 })).toBe(initial)
    expect(reorderReducer(initial, { type: "down", index: 2 })).toBe(initial)
    expect(moveRow(rows, 0, -1)).toBe(rows)
    expect(moveRow(rows, 2, 3)).toBe(rows)
  })

  it("restores the original order on cancel", () => {
    const initial = initialReorderState(rows)
    const moved = reorderReducer(reorderReducer(initial, { type: "down", index: 0 }), { type: "down", index: 1 })
    expect(ids(moved)).toEqual(["b", "c", "a"])
    const cancelled = reorderReducer(moved, { type: "cancel" })
    expect(ids(cancelled)).toEqual(["a", "b", "c"])
    expect(reorderDirty(cancelled)).toBe(false)
  })
})

describe("catalog row move wording", () => {
  it("names the controls and the Danish status message", () => {
    expect(catalogMoveLabel("up")).toBe("Flyt op")
    expect(catalogMoveLabel("down")).toBe("Flyt ned")
    expect(catalogMoveStatus("up")).toBe("Flyttet op")
    expect(catalogMoveStatus("down")).toBe("Flyttet ned")
  })
})
