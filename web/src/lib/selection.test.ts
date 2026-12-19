import { expect, test } from "vitest"
import { coverageYield, selectionShare } from "./selection"

test("vis kun udbytte når forbruget er kendt", () => {
  const data = { samples: 20, explore_limit: 10, attempts: 10, grabs: 6, covered: 1, unknown_cost: 0,
    open_attempts: 2, open_grabs: 1, open_unknown: 0, compared: 0, correct: 0, explored: 0, found: 0 }
  expect(coverageYield(data)).toBe("16,7")
  expect(coverageYield({ ...data, unknown_cost: 1 })).toBe("–")
  expect(coverageYield({ ...data, grabs: 0 })).toBe("–")
  expect(selectionShare(3, 4)).toBe("75 %")
  expect(selectionShare(0, 0)).toBe("–")
})
