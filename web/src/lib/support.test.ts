import { describe, expect, it } from "vitest"

import { supportActionStatusLabel } from "@/i18n"
import { supportActionUndoable, supportCategoryLabels } from "@/lib/support"

describe("problem reports", () => {
  it("names the two automatic report choices in plain Danish", () => {
    expect(supportCategoryLabels.wrong_language).toBe("Forkert sprog")
    expect(supportCategoryLabels.wont_start).toBe("Starter ikke")
  })

  it("only offers one-click undo for an applied automatic ban or failure", () => {
    expect(supportActionUndoable({ kind: "ban_release", status: "applied" })).toBe(true)
    expect(supportActionUndoable({ kind: "fail_release", status: "applied" })).toBe(true)
    expect(supportActionUndoable({ kind: "ban_release", status: "undone" })).toBe(false)
    expect(supportActionUndoable({ kind: "language_check", status: "applied" })).toBe(false)
  })

  it("turns automatic action status codes into Danish", () => {
    expect(supportActionStatusLabel("applied")).toBe("Udført")
    expect(supportActionStatusLabel("undone")).toBe("Fortrudt")
    expect(supportActionStatusLabel("failed")).toBe("Kunne ikke udføres")
  })
})
